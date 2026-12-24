//go:build windows

// Command s17 is the S17 spike: it measures the process layout and the
// IPC a Windows mosey server would need (docs/spikes/s17-win-layout).
// It is one binary with subcommands, as mosey is. Built with
// -H=windowsgui it is the GUI-subsystem parent of the detach tests.
//
// Every subcommand appends lines to the log named by -log (default
// s17.log beside the binary), so the GUI build, which has no console,
// reports the same way as the console build.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		// The GUI build started from Explorer gets no arguments: it
		// reads them from s17gui.args beside itself.
		self, _ := os.Executable()
		b, err := os.ReadFile(filepath.Join(filepath.Dir(self), "s17gui.args"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "usage: s17 SUBCOMMAND ...")
			os.Exit(2)
		}
		args = strings.Fields(string(b))
	}
	cmds := map[string]func([]string) error{
		"info":        cmdInfo,
		"launch":      cmdLaunch,
		"child":       cmdChild,
		"alive":       cmdAlive,
		"kill":        cmdKill,
		"pipeserver":  cmdPipeServer,
		"pipeclient":  cmdPipeClient,
		"afunix":      cmdAFUnix,
		"unixdial":    cmdUnixDial,
		"fakeagent":   cmdFakeAgent,
		"listpipes":   cmdListPipes,
		"localclient": cmdLocalClient,
		"launcher":    cmdLauncher,
		"spawner":     cmdSpawner,
		"udpbind":     cmdUDPBind,
		"windows":     cmdWindows,
		"filesock":    cmdFileSock,
	}
	cmds["script"] = func(a []string) error {
		// Each line of the file is one subcommand, run in this process:
		// so the GUI build can be the parent of several children.
		b, err := os.ReadFile(a[0])
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(b), "\n") {
			w := strings.Fields(line)
			if len(w) == 0 {
				continue
			}
			if f, ok := cmds[w[0]]; ok {
				if err := f(w[1:]); err != nil {
					logf("script: %s: %v", w[0], err)
				}
			}
		}
		return nil
	}
	f, ok := cmds[args[0]]
	if !ok {
		fmt.Fprintln(os.Stderr, "s17: unknown subcommand", args[0])
		os.Exit(2)
	}
	if err := f(args[1:]); err != nil {
		logf("%s: error: %v", args[0], err)
		fmt.Fprintln(os.Stderr, "s17:", args[0]+":", err)
		os.Exit(1)
	}
}
