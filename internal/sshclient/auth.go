package sshclient

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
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
// when the file is an unencrypted private key.
type identity struct {
	file   string
	pub    ssh.PublicKey
	signer ssh.Signer // nil: usable only through the agent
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
	signer, err := ssh.ParsePrivateKey(data)
	var pm *ssh.PassphraseMissingError
	switch {
	case err == nil:
		return identity{file: path, pub: signer.PublicKey(), signer: signer}, true, ""
	case errors.As(err, &pm):
		// An encrypted key: there is no passphrase prompt on the Go
		// path, so it is usable only through the agent (ssh.md §4.3).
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
		return identity{file: path, pub: pub}, true, ""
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
// does not have. notes say why a file gave no key; they are shown only
// when authentication fails.
func signers(files []string, identitiesOnly bool, ag sshagent.Agent) (out []ssh.Signer, notes []string) {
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
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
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
		case id.signer != nil:
			add(id.signer)
		default:
			notes = append(notes, fmt.Sprintf("%s: the agent does not have this key", id.file))
		}
	}
	return out, notes
}
