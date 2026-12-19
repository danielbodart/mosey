package sshclient

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

// agentConn connects to the agent that IdentityAgent selects, for
// authentication (ssh.md §6.1) [ssh: ssh_config(5) IdentityAgent]: none
// is no agent; "" and SSH_AUTH_SOCK are DialAgent; $VAR is the socket in
// that variable; anything else is a socket path, already expanded by
// sshconfig. nil and no error is no agent. An agent that cannot be
// reached is no agent too, as with ssh: the keys of the files still sign.
func (t Transport) agentConn(identityAgent string) (net.Conn, error) {
	path := identityAgent
	switch {
	case path == "none":
		return nil, nil
	case path == "" || path == "SSH_AUTH_SOCK":
		if t.DialAgent == nil {
			return nil, nil
		}
		return t.DialAgent()
	case strings.HasPrefix(path, "$"):
		ok := false
		if t.Env.LookupEnv != nil {
			path, ok = t.Env.LookupEnv(path[1:])
		}
		if !ok || path == "" {
			return nil, fmt.Errorf("IdentityAgent %s: the variable is not set", identityAgent)
		}
	}
	if t.DialSocket != nil {
		return t.DialSocket(path)
	}
	return net.Dial("unix", path)
}

// maxIdentityFile bounds an IdentityFile (ssh.md §4.3) [choice]: an
// RSA-16384 private key in OpenSSH format is about 12 KiB [derived].
const maxIdentityFile = 64 << 10

// identity is one IdentityFile: its public key, and a signer of its own
// when the file is an unencrypted private key. An encrypted key keeps the
// file's bytes, which a passphrase unlocks (ssh.md §4.3.1).
type identity struct {
	file   string
	pub    ssh.PublicKey
	signer ssh.AlgorithmSigner // nil: through the agent, or unlocked
	raw    any                 // the private key of signer
	// encrypted is a private key file that needs its passphrase; data
	// is the file.
	encrypted bool
	data      []byte
}

// readIdentity reads one IdentityFile (ssh.md §4.3). ok is false for a
// file that does not exist, which is skipped as ssh skips it. note says
// why a file that exists gives no key.
func readIdentity(path string) (id identity, ok bool, note string) {
	data, err := readBounded(path, maxIdentityFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return identity{}, false, ""
	case err != nil:
		return identity{}, false, fmt.Sprintf("%s: %v", path, err)
	}
	// A public key, one authorized_keys line: only through the agent.
	// Dan's config names .pub files in this way (ssh.md §4.3).
	if pub, _, _, rest, err := ssh.ParseAuthorizedKey(data); err == nil && len(bytes.TrimSpace(rest)) == 0 {
		return identity{file: path, pub: pub}, true, ""
	}
	raw, err := ssh.ParseRawPrivateKey(data)
	var pm *ssh.PassphraseMissingError
	switch {
	case err == nil:
		s, err := ssh.NewSignerFromKey(raw)
		if err != nil {
			return identity{}, false, fmt.Sprintf("%s is not a key: %v", path, err)
		}
		as, ok := s.(ssh.AlgorithmSigner)
		if !ok {
			return identity{}, false, fmt.Sprintf("%s: the key cannot choose its signature algorithm", path)
		}
		return identity{file: path, pub: s.PublicKey(), signer: as, raw: raw}, true, ""
	case errors.As(err, &pm):
		// An encrypted key: the agent signs if it has the key, else the
		// file does after a passphrase prompt (ssh.md §4.3, §4.3.1).
		pub := pm.PublicKey
		if pub == nil {
			data, err := readBounded(path+".pub", maxIdentityFile)
			if err != nil {
				return identity{}, false, fmt.Sprintf("%s is encrypted, and %s.pub cannot be read: %v", path, path, err)
			}
			if pub, _, _, _, err = ssh.ParseAuthorizedKey(data); err != nil {
				return identity{}, false, fmt.Sprintf("%s is encrypted, and %s.pub is not a public key: %v", path, path, err)
			}
		}
		return identity{file: path, pub: pub, encrypted: true, data: data}, true, ""
	}
	return identity{}, false, fmt.Sprintf("%s is not a key: %v", path, err)
}

// readBounded reads at most max bytes of name, and refuses a larger file.
func readBounded(name string, max int64) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("over %d KiB", max>>10)
	}
	return data, nil
}

// signers is the keys to offer, in the order ssh offers them (ssh.md
// §4.3): with IdentitiesOnly, only the IdentityFile keys, each through the
// agent if the agent has it, else from its file; without, the agent's
// keys in the agent's order, then the IdentityFile keys that the agent
// does not have. accepted is the PubkeyAcceptedAlgorithms list (ssh.md
// §3.9): a key with no algorithm in it is skipped, and an RSA key signs
// with its algorithms in the order of the list. notes say why a file or
// a key gave no signer; they are shown only when authentication fails.
// agentOnly is a forwarded login's (jump.md §14.2): a key that the agent
// does not have gives no signer, since a program on the jump host could
// not use the client's key files. fromFile, when set, gives the signer of
// a key file that the agent does not have, or a note (login.fromFile);
// with none, an unencrypted file signs and an encrypted one gives a note.
func signers(files []string, identitiesOnly bool, ag sshagent.Agent, accepted []string, agentOnly bool, fromFile func(identity) (ssh.Signer, string)) (out []ssh.Signer, notes []string) {
	var fromAgent []ssh.Signer
	if ag != nil {
		var err error
		if fromAgent, err = ag.Signers(); err != nil {
			notes = append(notes, fmt.Sprintf("the agent: %v", err))
			fromAgent = nil
		}
	}
	inAgent := map[string]ssh.Signer{}
	for _, s := range fromAgent {
		inAgent[string(s.PublicKey().Marshal())] = s
	}
	seen := map[string]bool{}
	add := func(s ssh.Signer) {
		k := string(s.PublicKey().Marshal())
		if seen[k] {
			return
		}
		seen[k] = true
		s, note := withAlgorithms(s, accepted)
		if note != "" {
			notes = append(notes, note)
			return
		}
		out = append(out, s)
	}
	if !identitiesOnly {
		for _, s := range fromAgent {
			add(s)
		}
	}
	for _, f := range files {
		id, ok, note := readIdentity(f)
		if note != "" {
			notes = append(notes, note)
		}
		if !ok {
			continue
		}
		switch s := inAgent[string(id.pub.Marshal())]; {
		case s != nil:
			add(s)
		case agentOnly:
			notes = append(notes, fmt.Sprintf("%s: a login through a jump host signs only with the agent, and the agent does not have this key", id.file))
		case fromFile != nil:
			s, note := fromFile(id)
			if note != "" {
				notes = append(notes, note)
			}
			if s != nil {
				add(s)
			}
		case id.signer != nil:
			add(id.signer)
		default:
			notes = append(notes, fmt.Sprintf("%s: the agent does not have this key", id.file))
		}
	}
	return out, notes
}

// signatureAlgorithms are the names in PubkeyAcceptedAlgorithms that a
// key of type keyType can sign with [x/crypto]: two for an RSA key or
// certificate, SHA-512 first; the key's own type for any other key.
func signatureAlgorithms(keyType string) []string {
	switch keyType {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	case ssh.CertAlgoRSAv01:
		return []string{ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSASHA256v01}
	}
	return []string{keyType}
}

// withAlgorithms is s limited to the algorithms of accepted, in the
// order of accepted, as ssh does with PubkeyAcceptedAlgorithms [ssh:
// ssh_config(5)] (ssh.md §4.3). note says why s gives no signer: none of
// its algorithms is in accepted. x/crypto then picks the first of the
// algorithms that the server's server-sig-algs also lists.
func withAlgorithms(s ssh.Signer, accepted []string) (ssh.Signer, string) {
	keyType := s.PublicKey().Type()
	var algos []string
	for _, a := range accepted {
		if slices.Contains(signatureAlgorithms(keyType), a) {
			algos = append(algos, a)
		}
	}
	if len(algos) == 0 {
		return nil, fmt.Sprintf("%s key %s: not in PubkeyAcceptedAlgorithms", keyType, ssh.FingerprintSHA256(s.PublicKey()))
	}
	if keyType != ssh.KeyAlgoRSA && keyType != ssh.CertAlgoRSAv01 {
		return s, ""
	}
	as, ok := s.(ssh.AlgorithmSigner)
	if !ok {
		return nil, fmt.Sprintf("%s key %s: the signer cannot choose its algorithm", keyType, ssh.FingerprintSHA256(s.PublicKey()))
	}
	// x/crypto names the signature of a certificate by the algorithm
	// under it: rsa-sha2-512 for rsa-sha2-512-cert-v01@openssh.com.
	for i, a := range algos {
		algos[i] = strings.TrimSuffix(a, "-cert-v01@openssh.com")
	}
	ms, err := ssh.NewSignerWithAlgorithms(as, algos)
	if err != nil {
		return nil, fmt.Sprintf("%s key %s: %v", keyType, ssh.FingerprintSHA256(s.PublicKey()), err)
	}
	return ms, ""
}
