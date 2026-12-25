//go:build windows

// Command s16 is spike S16: can proto and emu be sandboxed on Windows as
// D22 needs? One binary plays every part:
//
//	s16 suite -where ssh -out r.jsonl [-only a,b] [-mitscan]   the parent: run the battery under each spec
//	s16 supervise -out s.jsonl                                 respawn a sandboxed child five times
//	s16 profile -out p.jsonl                                   AppContainer profile: where it lives, cleanup
//	s16 cleanup                                                delete every profile this spike makes
//	s16 child                                                  the battery (started by the parent)
//	s16 sleep N                                                a same-user target holding N in memory
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const profileName = "mosey.s16.test"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: s16 suite|supervise|profile|cleanup|child|sleep")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "child":
		childMain()
	case "sleep":
		n, _ := strconv.ParseUint(os.Args[2], 10, 64)
		sleeperMain(n)
	case "suite":
		suiteMain(os.Args[2:])
	case "supervise":
		superviseMain(os.Args[2:])
	case "profile":
		profileMain(os.Args[2:])
	case "cleanup":
		for _, n := range []string{profileName, "mosey.s16.probe"} {
			fmt.Println(n, deleteAppContainerProfile(n))
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
}

// The mitigations every hardened spec uses: the ones the mitigation scan
// showed Go survives (FINDINGS §3.6).
func hardened() (uint64, uint64) {
	var m1, m2 uint64
	for _, n := range []string{"strict-handle", "win32k-disable", "ext-point-disable", "no-dynamic-code", "font-disable", "no-remote-images", "no-low-label-image", "prefer-system32", "ms-signed-only", "cfg", "heap-terminate", "bottom-up-aslr", "high-entropy-aslr", "force-relocate", "sehop", "dep"} {
		m1 |= mitigations1[n]
	}
	for _, n := range []string{"loader-integrity", "module-tamper", "restrict-ibp", "ssbd", "restrict-core-share", "fsctl-disable"} {
		m2 |= mitigations2[n]
	}
	return m1, m2
}

func specs(mitscan bool) []spec {
	m1, m2 := hardened()
	s := []spec{
		{Name: "none"},
		{Name: "low", Token: "low"},
		{Name: "restricted", Token: "restricted"},
		{Name: "lockdown", Token: "lockdown"},
		{Name: "job", Job: true},
		{Name: "nochild", NoChild: true},
		{Name: "mit", Mit1: m1, Mit2: m2},
		{Name: "ac", AC: "ac"},
		{Name: "ac-noprofile", AC: "ac-noprofile"},
		{Name: "lpac", AC: "lpac"},
		{Name: "lpac+reg", AC: "lpac", Caps: []string{"registryRead"}},
		{Name: "lpac+reg+all", AC: "lpac", Caps: []string{"registryRead"}, Job: true, NoChild: true, Mit1: m1, Mit2: m2},
		{Name: "restricted-nologon", Token: "restricted-nologon"},
		{Name: "lpac+reg+all+dacl", AC: "lpac", Caps: []string{"registryRead"}, Job: true, NoChild: true, Mit1: m1, Mit2: m2, ProcDACL: true},
		{Name: "ac+all", AC: "ac", Job: true, NoChild: true, Mit1: m1, Mit2: m2},
		{Name: "lpac+all", AC: "lpac", Job: true, NoChild: true, Mit1: m1, Mit2: m2},
		{Name: "restricted+all", Token: "restricted", Job: true, NoChild: true, Mit1: m1, Mit2: m2},
	}
	if mitscan {
		var names []string
		for n := range mitigations1 {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			s = append(s, spec{Name: "mit1:" + n, Mit1: mitigations1[n]})
		}
		names = names[:0]
		for n := range mitigations2 {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			s = append(s, spec{Name: "mit2:" + n, Mit2: mitigations2[n]})
		}
	}
	return s
}

func newEnv(where string) (*env, error) {
	exe, _ := os.Executable()
	e := &env{Where: where, Exe: exe, WorkDir: dirOf(exe), Profile: profileName}
	t := windows.GetCurrentProcessToken()
	u, err := t.GetTokenUser()
	if err != nil {
		return nil, err
	}
	e.UserSid, _ = u.User.Sid.Copy()
	g, err := t.GetTokenGroups()
	if err != nil {
		return nil, err
	}
	for _, x := range g.AllGroups() {
		if x.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID {
			e.LogonSid, _ = x.Sid.Copy()
		}
	}
	e.ACSid, err = createAppContainerProfile(profileName)
	if err != nil {
		return nil, err
	}
	// The LAN address: the source of a route to the remote host.
	if c, err := net.Dial("udp4", "10.0.0.1:9"); err == nil {
		e.LanIP = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	return e, nil
}

func dirOf(p string) string {
	i := strings.LastIndexByte(p, '\\')
	return p[:i]
}

func suiteMain(args []string) {
	fs := flag.NewFlagSet("suite", flag.ExitOnError)
	where := fs.String("where", "ssh", "label for this run's context")
	out := fs.String("out", "results.jsonl", "results file")
	only := fs.String("only", "", "comma-separated spec names")
	mitscan := fs.Bool("mitscan", false, "also run each mitigation alone")
	remote := fs.String("remote", "", "remote host IPv4 with UDP and TCP listeners")
	rudp := fs.Int("remote-udp", 47016, "")
	rtcp := fs.Int("remote-tcp", 47017, "")
	fs.Parse(args)
	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	e, err := newEnv(*where)
	if err != nil {
		enc.Encode(result{Where: *where, Cfg: "-", Test: "env", Detail: err.Error()})
		os.Exit(1)
	}
	defer func() {
		err := deleteAppContainerProfile(profileName)
		enc.Encode(result{Where: *where, Cfg: "-", Test: "profile-deleted", OK: err == nil, Detail: fmt.Sprint(err)})
	}()
	e.Remote, e.RemoteUDP, e.RemoteTCP = *remote, *rudp, *rtcp
	if err := e.start(); err != nil {
		enc.Encode(result{Where: *where, Cfg: "-", Test: "env-start", Detail: err.Error()})
		return
	}
	defer e.stop()
	self := windows.GetCurrentProcessToken()
	enc.Encode(result{Where: *where, Cfg: "-", Test: "parent", OK: true, Detail: fmt.Sprintf("elevated=%v user=%s logon=%v ac=%s lan=%s", self.IsElevated(), e.UserSid, e.LogonSid, e.ACSid, e.LanIP)})
	want := map[string]bool{}
	for _, n := range strings.Split(*only, ",") {
		if n != "" {
			want[n] = true
		}
	}
	for _, sp := range specs(*mitscan) {
		if len(want) > 0 && !want[sp.Name] {
			continue
		}
		for _, r := range e.run(sp) {
			r.Where = *where
			enc.Encode(r)
		}
		f.Sync()
	}
}

// superviseMain starts a sandboxed child (lpac+reg+all+dacl) that sends one
// datagram on an inherited socket and dies, five times, and measures how
// long from its death to the next instance's datagram arriving.
func superviseMain(args []string) {
	fs := flag.NewFlagSet("supervise", flag.ExitOnError)
	out := fs.String("out", "supervise.jsonl", "")
	where := fs.String("where", "ssh", "")
	fs.Parse(args)
	f, _ := os.Create(*out)
	defer f.Close()
	enc := json.NewEncoder(f)
	e, err := newEnv(*where)
	if err != nil {
		enc.Encode(result{Where: *where, Cfg: "supervise", Test: "env", Detail: err.Error()})
		return
	}
	defer deleteAppContainerProfile(profileName)
	if err := e.start(); err != nil {
		enc.Encode(result{Where: *where, Cfg: "supervise", Test: "env-start", Detail: err.Error()})
		return
	}
	defer e.stop()
	m1, m2 := hardened()
	for i := 0; i < 5; i++ {
		tag := fmt.Sprintf("sup-%d", i)
		sp := spec{Name: "supervise", AC: "lpac", Caps: []string{"registryRead"}, Job: true, NoChild: true, Mit1: m1, Mit2: m2, ProcDACL: true, Mode: "crash", Tag: tag}
		for _, r := range e.run(sp) {
			if r.Test == "sup-send" || r.Test == "exit" || r.Test == "respawn-latency" || r.Test == "launch" {
				r.Where, r.Test = *where, tag+":"+r.Test
				enc.Encode(r)
			}
		}
	}
}

// profileMain answers: is an AppContainer profile per-user and
// persistent, where does it live, and does delete remove it?
func profileMain(args []string) {
	fs := flag.NewFlagSet("profile", flag.ExitOnError)
	out := fs.String("out", "profile.jsonl", "")
	where := fs.String("where", "ssh", "")
	fs.Parse(args)
	f, _ := os.Create(*out)
	defer f.Close()
	enc := json.NewEncoder(f)
	put := func(test string, ok bool, d string) {
		enc.Encode(result{Where: *where, Cfg: "profile", Test: test, OK: ok, Detail: d})
	}
	const name = "mosey.s16.probe"
	t0 := time.Now()
	sid, err := createAppContainerProfile(name)
	if err != nil {
		put("create", false, err.Error())
		return
	}
	put("create", true, fmt.Sprintf("%s in %v", sid, time.Since(t0).Round(time.Microsecond)))
	n, _ := windows.UTF16PtrFromString(name)
	var s2 *windows.SID
	r, _, _ := procCreateAppContainerProf.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(n)), 0, 0, uintptr(unsafe.Pointer(&s2)))
	put("create-again", uint32(r) == hrAlreadyExists, fmt.Sprintf("HRESULT 0x%08x (0x800700B7 is already exists: the profile persists)", uint32(r)))
	d, _ := deriveAppContainerSid(name)
	put("derive-matches", d != nil && d.Equals(sid), fmt.Sprint(d))
	folder, err := appContainerFolder(sid)
	_, statErr := os.Stat(folder)
	put("folder", err == nil && statErr == nil, folder)
	key := `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings\` + sid.String()
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.READ)
	if err == nil {
		dn, _, _ := k.GetStringValue("DisplayName")
		k.Close()
		put("registry-mapping", true, `HKCU\`+key+" DisplayName="+dn)
	} else {
		put("registry-mapping", false, err.Error())
	}
	t1 := time.Now()
	err = deleteAppContainerProfile(name)
	put("delete", err == nil, fmt.Sprintf("%v in %v", err, time.Since(t1).Round(time.Microsecond)))
	_, statErr = os.Stat(folder)
	put("folder-gone", os.IsNotExist(statErr), fmt.Sprint(statErr))
	_, err = registry.OpenKey(registry.CURRENT_USER, key, registry.READ)
	put("registry-gone", err != nil, fmt.Sprint(err))
	noSid, _ := deriveAppContainerSid("mosey.s16.noprofile")
	f2, err := appContainerFolder(noSid)
	put("noprofile-folder", err == nil, fmt.Sprint(f2, " ", err))
}
