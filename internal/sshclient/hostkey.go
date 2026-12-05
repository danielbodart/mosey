package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/danielbodart/mosey/internal/agent"
)

// hostKeys is the known_hosts check for one destination (ssh.md §5).
type hostKeys struct {
	check ssh.HostKeyCallback
	files []string // the files that exist and were read, for messages
	addr  string   // host:port, the name known_hosts is asked about
	host  string   // as the user typed it, for messages
	algos []string // HostKeyAlgorithms (ssh.md §5.2)
	// accepted is the host key that known_hosts accepted in the first
	// key exchange: the key a session-bind must carry (ssh.md §6.3). A
	// later key exchange runs the callback again, so mu guards it.
	mu       sync.Mutex
	accepted ssh.PublicKey
}

// acceptedKey is the host key of the first key exchange, or nil.
func (h *hostKeys) acceptedKey() ssh.PublicKey {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.accepted
}

// UnknownHostError is a host that known_hosts does not list. It is a hard
// failure with no prompt, whatever StrictHostKeyChecking says (plan §5,
// ssh.md §5.3).
type UnknownHostError struct {
	Host  string
	Files []string
	// Types are the key types that known_hosts lists for the host, when
	// none of them is in ssh.md §5.2's table (an ssh-rsa key, say), or
	// when HostKeyAlgorithms has none of them (Allowed).
	Types []string
	// Allowed is the HostKeyAlgorithms list, when the table has an
	// algorithm for Types but the list has none of them (ssh.md §5.2).
	Allowed []string
}

func (e *UnknownHostError) Error() string {
	if len(e.Types) > 0 && len(e.Allowed) > 0 {
		return fmt.Sprintf("no usable host key for %s: known_hosts lists only %s, and HostKeyAlgorithms allows only %s",
			e.Host, strings.Join(e.Types, ", "), strings.Join(e.Allowed, ","))
	}
	if len(e.Types) > 0 {
		return fmt.Sprintf("no usable host key for %s: known_hosts lists only %s, which mosey's own SSH does not accept",
			e.Host, strings.Join(e.Types, ", "))
	}
	if len(e.Files) == 0 {
		return fmt.Sprintf("no known host key for %s: no known_hosts file exists", e.Host)
	}
	return fmt.Sprintf("no known host key for %s in %s", e.Host, strings.Join(e.Files, ", "))
}

// HostKeyError is a host key that is not the one known_hosts lists for
// the host, or one that known_hosts revokes (ssh.md §5.3).
type HostKeyError struct {
	Host    string
	Key     ssh.PublicKey
	Revoked bool
	Where   string // FILE:LINE of the listed or revoking key
}

func (e *HostKeyError) Error() string {
	fp := ssh.FingerprintSHA256(e.Key)
	if e.Revoked {
		return fmt.Sprintf("the host key of %s (%s) is revoked in %s", e.Host, fp, e.Where)
	}
	return fmt.Sprintf("the host key of %s (%s) is not the one known_hosts lists in %s: it has changed, or another host answers", e.Host, fp, e.Where)
}

// loadHostKeys reads the known_hosts files and finds the algorithms for
// the host before the dial. An unknown host stops here, before any packet
// is sent (ssh.md §5.2 step 2). name is the HostName, which known_hosts
// lists, with [name]:port when the port is not 22, as agent.Pin asks.
// allowed is the HostKeyAlgorithms list (ssh.md §3.9): the result is the
// algorithms of the known keys, in the order of allowed.
func loadHostKeys(host, name string, port int, files, allowed []string) (*hostKeys, error) {
	check, present, err := agent.KnownHosts(files)
	if err != nil {
		return nil, err
	}
	h := &hostKeys{check: check, files: present, addr: net.JoinHostPort(name, strconv.Itoa(port)), host: host}
	var types, known []string
	if check != nil {
		types = knownKeyTypes(check, h.addr)
		known = algorithmsFor(types)
		for _, a := range allowed {
			if slices.Contains(known, a) {
				h.algos = append(h.algos, a)
			}
		}
	}
	if len(h.algos) == 0 {
		e := &UnknownHostError{Host: host, Files: present, Types: types}
		if len(known) > 0 {
			e.Allowed = allowed
		}
		return nil, e
	}
	return h, nil
}

// anyRemote is the remote address given to the knownhosts callback. A
// host name is always given, so knownhosts only parses it: the check is
// by name, as ssh's with CheckHostIP no (its default), and a ProxyCommand
// has no address at all.
var anyRemote = &net.TCPAddr{IP: net.IPv4zero}

// callback is the HostKeyCallback for the key exchange. It ignores the
// remote address (see anyRemote) and keeps the key it accepts.
func (h *hostKeys) callback(_ string, _ net.Addr, key ssh.PublicKey) error {
	err := h.check(h.addr, anyRemote, key)
	var ke *knownhosts.KeyError
	var re *knownhosts.RevokedError
	switch {
	case err == nil:
		h.mu.Lock()
		if h.accepted == nil {
			h.accepted = key
		}
		h.mu.Unlock()
		return nil
	case errors.As(err, &re):
		return &HostKeyError{Host: h.host, Key: key, Revoked: true, Where: where(re.Revoked)}
	case errors.As(err, &ke) && len(ke.Want) > 0:
		return &HostKeyError{Host: h.host, Key: key, Where: where(ke.Want[0])}
	case errors.As(err, &ke):
		return &UnknownHostError{Host: h.host, Files: h.files}
	}
	return fmt.Errorf("checking the host key of %s: %w", h.host, err)
}

func where(k knownhosts.KnownKey) string { return k.Filename + ":" + strconv.Itoa(k.Line) }

// hostKeyAlgorithms is mosey's own HostKeyAlgorithms list: every
// algorithm of keyAlgorithms, in its order. The config can only narrow or
// reorder it (ssh.md §3.9).
var hostKeyAlgorithms = algorithmsFor(func() []string {
	var all []string
	for _, row := range keyAlgorithms {
		all = append(all, row.keyType)
	}
	return all
}())

// keyAlgorithms is ssh.md §5.2's table, in its order: the signature
// algorithms for each key type. The post-quantum composite comes first,
// so a host that known_hosts lists with it signs with it
// [draft-ietf-sshm-composite-sigs]. There is no ssh-rsa row: no host
// Dan reaches with mosey has only an RSA key, and the one RSA host, the
// modem, is refused anyway (ssh.md §3.8). There is no certificate row: a
// host certificate needs @cert-authority, which mosey does not use
// (ssh.md §5.1).
var keyAlgorithms = []struct {
	keyType string
	algos   []string
}{
	{ssh.KeyAlgoMLDSA44Ed25519, []string{ssh.KeyAlgoMLDSA44Ed25519}},
	{ssh.KeyAlgoED25519, []string{ssh.KeyAlgoED25519}},
	{ssh.KeyAlgoECDSA256, []string{ssh.KeyAlgoECDSA256}},
	{ssh.KeyAlgoECDSA384, []string{ssh.KeyAlgoECDSA384}},
	{ssh.KeyAlgoECDSA521, []string{ssh.KeyAlgoECDSA521}},
	{ssh.KeyAlgoSKED25519, []string{ssh.KeyAlgoSKED25519}},
	{ssh.KeyAlgoSKECDSA256, []string{ssh.KeyAlgoSKECDSA256}},
}

// HostKeyAlgorithms is the HostKeyAlgorithms for addr from what check
// knows (ssh.md §5.2). It asks check about a new random Ed25519 key,
// which no file lists, so check returns a *knownhosts.KeyError whose Want
// is every key the files list for addr, @cert-authority keys too
// [x/crypto]. Each is checked again, so a @cert-authority key (refused
// by agent.KnownHosts) and a revoked key give no type. Each key type maps to
// its algorithms, in the order of the table, with no duplicates. An empty
// result is an unknown host.
func HostKeyAlgorithms(check ssh.HostKeyCallback, addr string) []string {
	return algorithmsFor(knownKeyTypes(check, addr))
}

// knownKeyTypes is the type of each key that check accepts for addr, in
// the order of the files, with no duplicates (HostKeyAlgorithms).
func knownKeyTypes(check ssh.HostKeyCallback, addr string) []string {
	_, probe, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	pub, err := ssh.NewPublicKey(probe.Public())
	if err != nil {
		return nil
	}
	var ke *knownhosts.KeyError
	if err := check(addr, anyRemote, pub); !errors.As(err, &ke) {
		return nil
	}
	var types []string
	for _, k := range ke.Want {
		// Want also has a key that is listed for the host and revoked
		// elsewhere [x/crypto]. Its type must not lead the list: the
		// server would then show the revoked key, and fail, when it has
		// another key that known_hosts accepts.
		// A type already found needs no second check.
		if !slices.Contains(types, k.Key.Type()) && check(addr, anyRemote, k.Key) == nil {
			types = append(types, k.Key.Type())
		}
	}
	return types
}

// algorithmsFor maps key types to their algorithms, in the order of the
// table. A type that is not in the table gives none.
func algorithmsFor(types []string) []string {
	var out []string
	for _, row := range keyAlgorithms {
		if slices.Contains(types, row.keyType) {
			out = append(out, row.algos...)
		}
	}
	return out
}
