package agent

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// MaxKnownHosts bounds one known_hosts file (ssh.md §5.1) [choice]: a
// file of 100 000 hosts with Ed25519 keys is about 10 MiB [derived].
const MaxKnownHosts = 16 << 20

// KnownHosts is the known_hosts check that Pin and mosey's own SSH share
// (plan §5, ssh.md §5.1): knownhosts.New over the files that exist. It
// returns the files it read. Files that do not exist are skipped; a file
// over MaxKnownHosts is an error, because known_hosts is attacker input
// and x/crypto reads all of it. With no file present the callback is nil:
// every host is unknown.
func KnownHosts(files []string) (ssh.HostKeyCallback, []string, error) {
	var present []string
	ca := map[string]bool{}
	for _, f := range files {
		st, err := os.Stat(f)
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return nil, nil, fmt.Errorf("reading %s: %w", f, err)
		case st.Size() > MaxKnownHosts:
			return nil, nil, fmt.Errorf("reading %s: over %d MiB", f, MaxKnownHosts>>20)
		}
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, nil, fmt.Errorf("reading %s: %w", f, err)
		}
		authorityKeys(data, ca)
		present = append(present, f)
	}
	if len(present) == 0 {
		return nil, nil, nil
	}
	check, err := knownhosts.New(present...)
	if err != nil {
		return nil, nil, fmt.Errorf("reading known_hosts: %w", err)
	}
	return func(addr string, remote net.Addr, key ssh.PublicKey) error {
		// knownhosts takes a @cert-authority key that is shown as a
		// plain host key as if it were listed for the host [x/crypto].
		// mosey uses no CA (bootstrap.md §14, ssh.md §5.1), so a host
		// known only through a CA is unknown, whatever key it shows.
		if ca[string(key.Marshal())] {
			return &knownhosts.KeyError{}
		}
		return check(addr, remote, key)
	}, present, nil
}

// authorityKeys adds to ca every key on a @cert-authority line of a
// known_hosts file: each field that decodes as a key, so it is a
// superset of what knownhosts reads there.
func authorityKeys(data []byte, ca map[string]bool) {
	for _, line := range bytes.Split(data, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) == 0 || string(f[0]) != "@cert-authority" {
			continue
		}
		for _, field := range f[1:] {
			blob, err := base64.StdEncoding.DecodeString(string(field))
			if err != nil {
				continue
			}
			if k, err := ssh.ParsePublicKey(blob); err == nil {
				ca[string(k.Marshal())] = true
			}
		}
	}
}

// Pin checks that key, a captured bind's host key, is one the user's
// known_hosts files list for host at port (agent.md §2.3): the host ssh
// just checked, by HostKeyAlias if there is one. A valid bind proves only
// that some host key signed some session id; this ties it to the
// destination. Files that do not exist are skipped; hashed entries match;
// @revoked refuses; a host known only through @cert-authority does not
// match, so it gets no agent (bootstrap.md §14). Unlike ssh, a plain
// host pattern with capitals in it does not match the lowercased name
// ssh -G prints: a known limitation of the knownhosts matcher, named in
// agent.md §2.3.
func Pin(key ssh.PublicKey, host string, port int, files []string) error {
	check, _, err := KnownHosts(files)
	if err != nil {
		return err
	}
	if check == nil {
		return fmt.Errorf("no known_hosts file lists %s", host)
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	// The remote address is not consulted when a host name is given; it
	// only has to parse.
	err = check(addr, &net.TCPAddr{IP: net.IPv4zero, Port: port}, key)
	var ke *knownhosts.KeyError
	var re *knownhosts.RevokedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &re):
		return fmt.Errorf("the bind's host key is revoked in %s", re.Revoked.Filename)
	case errors.As(err, &ke) && len(ke.Want) > 0:
		return fmt.Errorf("the bind's host key is not the one known_hosts lists for %s", knownhosts.Normalize(addr))
	case errors.As(err, &ke):
		return fmt.Errorf("the bind's host key is not in known_hosts for %s", knownhosts.Normalize(addr))
	}
	return fmt.Errorf("checking the bind's host key: %w", err)
}
