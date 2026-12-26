//go:build linux || darwin

package client

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// promptSignals are the signals that readpassphrase(3) catches while
// its prompt is open, as OpenSSH's prompt does: each would otherwise
// stop or end mosey with the echo of the user's terminal off. SIGALRM
// is in readpassphrase's list too, but a Go program ignores it unless
// it asks for it, so it cannot leave the echo off [D: Claude,
// 2026-12-26].
var promptSignals = []os.Signal{
	syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM,
	syscall.SIGTSTP, syscall.SIGTTIN, syscall.SIGTTOU,
}

// guardSignals catches promptSignals until stop: a signal puts the echo
// back, then acts as it would have acted without the prompt, as in
// readpassphrase(3).
//
//   - A stop signal (SIGTSTP, SIGTTIN, SIGTTOU) stops the process. When
//     the process continues, the echo goes off again and again writes
//     the prompt, so the user can type the passphrase.
//   - Another signal comes again with the action that it has without
//     the prompt: Go's default, which ends the process, or the handler
//     of another part of mosey, which got the signal too. internal/app
//     ends the prompt's context on SIGTERM and SIGHUP, for example. The
//     echo stays on until the prompt ends.
//
// A signal that the process ignores stays ignored: Notify would turn it
// on (os/signal, "SIGHUP, SIGINT ignored at start").
//
// Go keeps its own handler for a stop signal after Stop, and that
// handler does not stop the process. So a stop signal is sent again as
// SIGSTOP, which has the same action and which no handler can take
// [D: Claude, 2026-12-26]. guardSignals waits for SIGCONT before it
// turns the echo off again, so the echo never goes off while the
// process is stopped.
func guardSignals(g *echoGuard, again func() error, interrupt func(error)) (stop func()) {
	var sigs []os.Signal
	for _, s := range promptSignals {
		if !signal.Ignored(s) {
			sigs = append(sigs, s)
		}
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sigs...)
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-done:
				return
			case s := <-ch:
				g.on()
				signal.Stop(ch)
				sig := s.(syscall.Signal)
				if sig == syscall.SIGTSTP || sig == syscall.SIGTTIN || sig == syscall.SIGTTOU {
					cont := make(chan os.Signal, 1)
					signal.Notify(cont, syscall.SIGCONT)
					syscall.Kill(os.Getpid(), syscall.SIGSTOP)
					<-cont
					signal.Stop(cont)
					signal.Notify(ch, sigs...)
					if err := g.off(); err != nil {
						interrupt(fmt.Errorf("turning off the echo of the terminal again: %w", err))
						return
					}
					if err := again(); err != nil {
						interrupt(err)
						return
					}
					continue
				}
				syscall.Kill(os.Getpid(), sig)
				<-done
				return
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
		<-finished
	}
}
