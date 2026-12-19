package sshclient

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/danielbodart/mosey/internal/nocore"
)

// Prompts are how a login asks the user (ssh.md §4.3.1 to §4.3.4). The
// frontend gives them: the terminal, an askpass program or moseygui's
// surface. A nil function asks nothing.
type Prompts struct {
	// Passphrase asks for a key file's passphrase with prompt. The caller
	// zeroes what it gives back. An empty passphrase declines the key.
	Passphrase func(ctx context.Context, prompt string) ([]byte, error)
}

// MaxSecret bounds one passphrase, one askpass line and one SecretField
// value (ui.md §15) [choice: far longer than a passphrase that a person
// types].
const MaxSecret = 1024

// maxTries is how many passphrases a key gets before mosey goes on to the
// next key [ssh: NumberOfPasswordPrompts' default, 3; checked black-box,
// OpenSSH 10.6p2: three wrong passphrases, then the next key] (ssh.md
// §4.3.1).
const maxTries = 3

var (
	// ErrNoPassphrase is a key that the user declined with an empty
	// passphrase (ssh.md §4.3.1).
	ErrNoPassphrase = errors.New("no passphrase was given")
	// ErrBadPassphrase is a key that got maxTries wrong passphrases.
	ErrBadPassphrase = fmt.Errorf("%d wrong passphrases", maxTries)
)

// PassphraseError is why a key file gave no signature in this login: a
// decline, wrong passphrases, or a prompt that failed. mosey then goes on
// to the next key (ssh.md §4.3.1).
type PassphraseError struct {
	File string
	Err  error
}

func (e *PassphraseError) Error() string { return e.File + ": " + e.Err.Error() }
func (e *PassphraseError) Unwrap() error { return e.Err }

// KeyStore keeps the keys that a passphrase unlocked, and the keys that
// the user declined, for the life of the process (ssh.md §4.3.1). Every
// copy of a Transport shares one, so a reconnect and the three logins of
// an upload start ask no more. Two logins at once ask once: the store
// lets one key prompt at a time, and the second login finds the key that
// the first one unlocked.
type KeyStore struct {
	// sem lets one key prompt at a time. A channel, so that a login that
	// waits for another login's prompt can stop when its context ends.
	sem chan struct{}
	// mu guards the maps and done, for a moment each time: a login that
	// only looks never waits for a prompt.
	mu       sync.Mutex
	held     map[string]*unlocked
	declined map[string]error
	// denyDump keeps the process out of core dumps and debuggers before
	// the first prompt (threat-model.md §4.17); done says it ran.
	denyDump func() error
	done     bool
}

// unlocked is a key that a passphrase unlocked: its signer, and the raw
// key that an agent add takes.
type unlocked struct {
	signer ssh.AlgorithmSigner
	raw    any
}

// NewKeyStore is an empty store. Before the first prompt it calls
// nocore.NotDumpable, which on Linux the client has already done
// (nocore.Process), and which does nothing on darwin.
func NewKeyStore() *KeyStore {
	return newKeyStore(nocore.NotDumpable)
}

func newKeyStore(denyDump func() error) *KeyStore {
	return &KeyStore{
		sem:      make(chan struct{}, 1),
		held:     map[string]*unlocked{},
		declined: map[string]error{},
		denyDump: denyDump,
	}
}

func (k *KeyStore) lock(ctx context.Context) error {
	select {
	case k.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (k *KeyStore) unlock() { <-k.sem }

// keyName is how the store knows a key: its file and its public key, so
// another key at the same path is another key.
func keyName(id identity) string { return id.file + "\x00" + string(id.pub.Marshal()) }

// state is what the store knows of id: the unlocked key, or why the user
// declined it, or neither.
func (k *KeyStore) state(id identity) (*unlocked, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.held[keyName(id)], k.declined[keyName(id)]
}

// unlockKey gives id's key, unlocked with a passphrase from ask (ssh.md
// §4.3.1): the held key when an earlier login unlocked it, or the reason
// it was declined. Else it asks up to maxTries times. An empty
// passphrase, or maxTries wrong ones, declines the key for the process.
// A prompt that fails declines it for this login only. Every passphrase
// is zeroed at once after the parse.
func (k *KeyStore) unlockKey(ctx context.Context, id identity, ask func(ctx context.Context, prompt string) ([]byte, error)) (*unlocked, error) {
	if err := k.lock(ctx); err != nil {
		return nil, err
	}
	defer k.unlock()
	if u, err := k.state(id); u != nil || err != nil {
		return u, err
	}
	if err := k.keepOutOfDumps(); err != nil {
		return nil, &PassphraseError{File: id.file, Err: err}
	}
	prompt := fmt.Sprintf("Enter passphrase for key '%s': ", id.file)
	for range maxTries {
		pass, err := ask(ctx, prompt)
		if err != nil {
			clear(pass)
			return nil, &PassphraseError{File: id.file, Err: err}
		}
		if len(pass) == 0 {
			return nil, k.decline(id, ErrNoPassphrase)
		}
		raw, err := ssh.ParseRawPrivateKeyWithPassphrase(id.data, pass)
		clear(pass)
		if errors.Is(err, x509.IncorrectPasswordError) {
			continue
		}
		if err != nil {
			return nil, &PassphraseError{File: id.file, Err: err}
		}
		u, err := newUnlocked(raw, id.pub)
		if err != nil {
			return nil, &PassphraseError{File: id.file, Err: err}
		}
		k.mu.Lock()
		k.held[keyName(id)] = u
		k.mu.Unlock()
		return u, nil
	}
	return nil, k.decline(id, ErrBadPassphrase)
}

// decline keeps id as declined for the life of the process, with why.
func (k *KeyStore) decline(id identity, why error) error {
	err := &PassphraseError{File: id.file, Err: why}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.declined[keyName(id)] = err
	return err
}

// keepOutOfDumps calls denyDump once, before the first prompt. A platform
// with no such call is not an error (threat-model.md §4.17).
func (k *KeyStore) keepOutOfDumps() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.done || k.denyDump == nil {
		return nil
	}
	if err := k.denyDump(); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return fmt.Errorf("keeping the key out of core dumps: %w", err)
	}
	k.done = true
	return nil
}

// newUnlocked is the signer of raw, which must be the key of pub: a key
// file whose public part does not match its private part signs nothing.
func newUnlocked(raw any, pub ssh.PublicKey) (*unlocked, error) {
	s, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(s.PublicKey().Marshal(), pub.Marshal()) {
		return nil, errors.New("the private key does not match its public key")
	}
	as, ok := s.(ssh.AlgorithmSigner)
	if !ok {
		return nil, errors.New("the key cannot choose its signature algorithm")
	}
	return &unlocked{signer: as, raw: raw}, nil
}

// login is one connection's use of the key files (ssh.md §4.3): which
// keys may ask, which signed, and the notes for a failed login.
type login struct {
	ctx   context.Context
	store *KeyStore
	// prompts are the user's, or nil functions on a batch login: a
	// reconnect, or BatchMode yes (ssh.md §4.3.2).
	prompts Prompts

	mu    sync.Mutex
	notes []string
	// failed is the key whose signer failed last, which AuthCallback goes
	// on from; nil when none has failed since.
	failed ssh.PublicKey
}

func (l *login) note(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.notes = append(l.notes, s)
}

func (l *login) allNotes() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.notes...)
}

// fromFile is the signer of a key file that the agent does not have, or
// a note that says why there is none (ssh.md §4.3). An unencrypted key
// signs at once. An encrypted key signs through a lazy signer that asks
// for its passphrase only once the server accepts the key, on a login
// that may ask. A batch login uses a key that an earlier prompt unlocked.
// A declined key is not offered again.
func (l *login) fromFile(id identity) (ssh.Signer, string) {
	switch {
	case !id.encrypted && id.signer == nil:
		// A public key file: only the agent could sign.
		return nil, fmt.Sprintf("%s: the agent does not have this key", id.file)
	case !id.encrypted:
		return id.signer, ""
	}
	held, declined := l.store.state(id)
	switch {
	case held != nil:
		return held.signer, ""
	case declined != nil:
		return nil, declined.Error()
	case l.prompts.Passphrase == nil:
		return nil, fmt.Sprintf("%s: the agent does not have this key, and this login asks for no passphrase", id.file)
	}
	return &fileSigner{l: l, id: id}, ""
}

// after is the keys of offered after the one whose signer failed, for
// a new publickey method on the same connection (ssh.md §4.3.1): x/crypto
// stops its method when a signer fails, and ssh goes on to the next key.
// It is nil when no signer failed since the last call.
func (l *login) after(offered []ssh.Signer) []ssh.Signer {
	l.mu.Lock()
	failed := l.failed
	l.failed = nil
	l.mu.Unlock()
	if failed == nil {
		return nil
	}
	for i, s := range offered {
		if bytes.Equal(s.PublicKey().Marshal(), failed.Marshal()) {
			return offered[i+1:]
		}
	}
	return nil
}

// fileSigner signs with a key file: it unlocks an encrypted key when the
// server has accepted it (ssh.md §4.3.1). It is an
// AlgorithmSigner, so that an RSA key still chooses its algorithm
// (withAlgorithms).
type fileSigner struct {
	l  *login
	id identity
}

func (s *fileSigner) PublicKey() ssh.PublicKey { return s.id.pub }

func (s *fileSigner) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	return s.SignWithAlgorithm(rand, data, "")
}

func (s *fileSigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	u := &unlocked{signer: s.id.signer, raw: s.id.raw}
	if s.id.encrypted {
		var err error
		if u, err = s.l.store.unlockKey(s.l.ctx, s.id, s.l.prompts.Passphrase); err != nil {
			s.l.note(err.Error())
			s.l.mu.Lock()
			s.l.failed = s.id.pub
			s.l.mu.Unlock()
			return nil, err
		}
	}
	sig, err := u.signer.SignWithAlgorithm(rand, data, algorithm)
	if err != nil {
		return nil, err
	}
	return sig, nil
}
