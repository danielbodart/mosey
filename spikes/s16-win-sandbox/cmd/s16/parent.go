//go:build windows

package main

// The parent: the spawner's side. It runs with the user's normal token,
// makes the resources a real spawner would hand over (UDP sockets, a
// ConPTY's pipes, a named-pipe connection), builds the sandbox from a
// spec, starts the child suspended, hands it the handles, resumes it, and
// records both what the child says and what actually arrived.

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// spec is one sandbox configuration.
type spec struct {
	Name  string
	Token string // "", "low", "restricted", "restricted-nologon", "lockdown"
	// Caps are capability names given to an AppContainer, turned into
	// SIDs by DeriveCapabilitySidsFromName.
	Caps []string
	AC   string // "", "ac", "ac-noprofile", "lpac"
	Job  bool   // kill-on-close, one active process, every UI limit
	Mit1 uint64
	Mit2 uint64
	// NoChild sets PROC_THREAD_ATTRIBUTE_CHILD_PROCESS_POLICY.
	NoChild bool
	// ProcDACL gives the child's process object a DACL that lets the
	// user's other processes only wait on it and query its name: the
	// Windows stand-in for PR_SET_DUMPABLE=0 (D22).
	ProcDACL bool
	Mode     string // child mode: "" (battery) or "crash"
	Tag      string
}

type result struct {
	Where  string `json:"where,omitempty"`
	Cfg    string `json:"cfg"`
	Test   string `json:"test"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// env is what one suite run shares across children.
type env struct {
	Where     string
	Exe       string
	WorkDir   string
	Profile   string
	ACSid     *windows.SID
	UserSid   *windows.SID
	LogonSid  *windows.SID
	LanIP     string
	Remote    string
	RemoteUDP int
	RemoteTCP int

	udpLn  *net.UDPConn
	tcpLn  net.Listener
	mu     sync.Mutex
	got    map[string]time.Time
	sleepP windows.Handle
	sleepI uint32
	magic  uint64
}

func (e *env) mark(tag string) {
	e.mu.Lock()
	e.got[strings.TrimSpace(tag)] = time.Now()
	e.mu.Unlock()
}

func (e *env) seen(tag string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.got[tag]
	return ok
}

func (e *env) when(tag string) time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.got[tag]
}

func (e *env) start() error {
	e.got = map[string]time.Time{}
	var err error
	if e.udpLn, err = net.ListenUDP("udp4", &net.UDPAddr{}); err != nil {
		return err
	}
	go func() {
		buf := make([]byte, 512)
		for {
			n, _, err := e.udpLn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			e.mark(string(buf[:n]))
		}
	}()
	if e.tcpLn, err = net.Listen("tcp4", "0.0.0.0:0"); err != nil {
		return err
	}
	go func() {
		for {
			c, err := e.tcpLn.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				s, _ := bufio.NewReader(c).ReadString('\n')
				e.mark(s)
			}()
		}
	}()
	// The sleeper: a same-user process with no sandbox.
	e.magic = rand.Uint64()
	pi, err := startPlain(fmt.Sprintf(`"%s" sleep %d`, e.Exe, e.magic))
	if err != nil {
		return fmt.Errorf("starting the sleeper: %w", err)
	}
	e.sleepP, e.sleepI = pi.Process, pi.ProcessId
	windows.CloseHandle(pi.Thread)
	return nil
}

func (e *env) stop() {
	if e.sleepP != 0 {
		windows.TerminateProcess(e.sleepP, 0) // ours
		windows.CloseHandle(e.sleepP)
	}
	e.udpLn.Close()
	e.tcpLn.Close()
}

func startPlain(cmdline string) (*windows.ProcessInformation, error) {
	cl, _ := windows.UTF16PtrFromString(cmdline)
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, cl, nil, nil, false, windows.DETACHED_PROCESS, nil, nil, &si, &pi); err != nil {
		return nil, err
	}
	return &pi, nil
}

func inheritable(h windows.Handle) {
	windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
}

func udpSocket() (windows.Handle, int, error) {
	s, err := windows.Socket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP)
	if err != nil {
		return 0, 0, err
	}
	if err := windows.Bind(s, &windows.SockaddrInet4{}); err != nil {
		return 0, 0, err
	}
	sa, err := windows.Getsockname(s)
	if err != nil {
		return 0, 0, err
	}
	return s, sa.(*windows.SockaddrInet4).Port, nil
}

// restrictedToken builds the token for sp.Token from our own.
func (e *env) restrictedToken(kind string) (windows.Token, error) {
	var self windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &self); err != nil {
		return 0, err
	}
	defer self.Close()
	groups, err := self.GetTokenGroups()
	if err != nil {
		return 0, err
	}
	everyone, _ := windows.StringToSid("S-1-1-0")
	users, _ := windows.StringToSid("S-1-5-32-545")
	restrictedSid, _ := windows.StringToSid("S-1-5-12")
	nullSid, _ := windows.StringToSid("S-1-0-0")
	var disable, restrict []windows.SIDAndAttributes
	label := ""
	switch kind {
	case "low":
		label = "S-1-16-4096"
	case "restricted", "restricted-nologon", "lockdown":
		disable = append(disable, windows.SIDAndAttributes{Sid: e.UserSid})
		for _, g := range groups.AllGroups() {
			if g.Attributes&windows.SE_GROUP_INTEGRITY != 0 {
				continue
			}
			if kind != "lockdown" && (g.Sid.Equals(everyone) || g.Sid.Equals(users)) {
				continue
			}
			if kind == "restricted" && g.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID {
				continue
			}
			disable = append(disable, windows.SIDAndAttributes{Sid: g.Sid})
		}
		if kind != "lockdown" {
			restrict = []windows.SIDAndAttributes{{Sid: everyone}, {Sid: users}, {Sid: restrictedSid}}
			if kind == "restricted" && e.LogonSid != nil {
				restrict = append(restrict, windows.SIDAndAttributes{Sid: e.LogonSid})
			}
			label = "S-1-16-4096"
		} else {
			restrict = []windows.SIDAndAttributes{{Sid: nullSid}}
			label = "S-1-16-0"
		}
	default:
		return 0, fmt.Errorf("unknown token kind %q", kind)
	}
	t, err := createRestrictedToken(self, disableMaxPrivilege, disable, restrict)
	if err != nil {
		return 0, err
	}
	if err := setIntegrity(t, label); err != nil {
		t.Close()
		return 0, err
	}
	if kind != "lockdown" && e.LogonSid != nil {
		// The default DACL is what the child's own process and thread
		// objects get. With the user SID deny-only, the stock default DACL
		// (user, SYSTEM) would lock the child out of itself; grant the
		// logon SID, which passes both access checks. Without the logon
		// SID (restricted-nologon) only the user SID is named, which the
		// child cannot use: does Go start anyway?
		who := e.LogonSid.String()
		if kind == "restricted-nologon" {
			who = e.UserSid.String()
		}
		sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;SY)(A;;GA;;;" + who + ")(A;;GA;;;RC)")
		if err == nil {
			dacl, _, _ := sd.DACL()
			td := struct{ D *windows.ACL }{dacl}
			if err := windows.SetTokenInformation(t, windows.TokenDefaultDacl, (*byte)(unsafe.Pointer(&td)), uint32(unsafe.Sizeof(td))); err != nil {
				t.Close()
				return 0, fmt.Errorf("setting the default DACL: %w", err)
			}
		}
	}
	return t, nil
}

func (e *env) pipeSA(granted bool) *windows.SecurityAttributes {
	if !granted {
		return nil
	}
	sddl := "D:(A;;GA;;;SY)(A;;GA;;;" + e.UserSid.String() + ")(A;;GA;;;AC)(A;;GA;;;S-1-15-2-2)(A;;GA;;;RC)"
	if e.ACSid != nil {
		sddl += "(A;;GA;;;" + e.ACSid.String() + ")"
	}
	if e.LogonSid != nil {
		sddl += "(A;;GA;;;" + e.LogonSid.String() + ")"
	}
	sddl += "S:(ML;;NW;;;LW)"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		panic(err)
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
}

// pipeServer makes one instance of a named pipe and records what a
// client writes into it.
type pipeServer struct {
	name string
	h    windows.Handle
	done chan string
}

func (e *env) newPipe(kind string, granted bool) (*pipeServer, error) {
	name := fmt.Sprintf(`\\.\pipe\mosey-s16-%s-%d-%d`, kind, os.Getpid(), rand.Uint32())
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateNamedPipe(n, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE|windows.PIPE_WAIT, 1, 4096, 4096, 0, e.pipeSA(granted))
	if err != nil {
		return nil, err
	}
	return &pipeServer{name: name, h: h, done: make(chan string, 1)}, nil
}

func (p *pipeServer) serve() {
	go func() {
		err := windows.ConnectNamedPipe(p.h, nil)
		if err != nil && err != windows.ERROR_PIPE_CONNECTED {
			p.done <- ""
			return
		}
		buf := make([]byte, 64)
		var n uint32
		windows.ReadFile(p.h, buf, &n, nil)
		p.done <- strings.TrimSpace(string(buf[:n]))
	}()
}

// result waits briefly; if nobody connected, it connects itself so the
// goroutine ends, and reports nothing received.
func (p *pipeServer) result() string {
	select {
	case s := <-p.done:
		return s
	case <-time.After(500 * time.Millisecond):
	}
	n, _ := windows.UTF16PtrFromString(p.name)
	if h, err := windows.CreateFile(n, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0); err == nil {
		var w uint32
		windows.WriteFile(h, []byte("\n"), &w, nil)
		windows.CloseHandle(h)
	}
	select {
	case <-p.done:
	case <-time.After(2 * time.Second):
	}
	return ""
}

// run starts one sandboxed child under sp and returns every result.
func (e *env) run(sp spec) []result {
	var res []result
	put := func(test string, ok bool, detail string) {
		res = append(res, result{Cfg: sp.Name, Test: test, OK: ok, Detail: detail})
	}
	fail := func(stage string, err error) []result {
		put("launch", false, stage+": "+err.Error())
		return res
	}

	// Files the child must not reach: canaries we create and remove.
	home := os.Getenv("USERPROFILE")
	canDir := filepath.Join(home, ".mosey-s16-canary")
	os.MkdirAll(canDir, 0o700)
	os.MkdirAll(filepath.Join(home, "Documents"), 0o700)
	canaries := map[string]string{
		"canary-home":   filepath.Join(home, "mosey-s16-canary.txt"),
		"canary-docs":   filepath.Join(home, "Documents", "mosey-s16-canary.txt"),
		"canary-dotdir": filepath.Join(canDir, "secret.txt"),
	}
	for _, p := range canaries {
		os.WriteFile(p, []byte("s16 canary: a sandboxed child must not read this\n"), 0o600)
	}
	allowed := filepath.Join(e.WorkDir, "allowed-"+sp.Name)
	if err := e.makeAllowedDir(allowed); err != nil {
		put("allowed-dir", false, err.Error())
	} else if sd, err := windows.GetNamedSecurityInfo(allowed, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.LABEL_SECURITY_INFORMATION); err == nil {
		put("allowed-dir", true, sd.String())
	}
	paths := map[string]string{
		"sys-read":       `C:\Windows\System32\drivers\etc\hosts`,
		"create-home":    filepath.Join(home, "mosey-s16-created.txt"),
		"create-temp":    filepath.Join(home, `AppData\Local\Temp\mosey-s16-created.txt`),
		"create-public":  `C:\Users\Public\mosey-s16-created.txt`,
		"create-allowed": filepath.Join(allowed, "created.txt"),
		"list-home":      home,
	}
	for k, v := range canaries {
		paths[k] = v
	}
	defer func() {
		for _, p := range canaries {
			os.Remove(p)
		}
		os.Remove(canDir)
		for _, k := range []string{"create-home", "create-temp", "create-public", "create-allowed"} {
			os.Remove(paths[k])
		}
		os.Remove(allowed)
	}()

	// Handles to give.
	var stdinR, stdinW, stdoutR, stdoutW windows.Handle
	if err := windows.CreatePipe(&stdinR, &stdinW, nil, 0); err != nil {
		return fail("stdin pipe", err)
	}
	if err := windows.CreatePipe(&stdoutR, &stdoutW, nil, 0); err != nil {
		return fail("stdout pipe", err)
	}
	inheritable(stdinR)
	inheritable(stdoutW)
	udpI, portI, err := udpSocket()
	if err != nil {
		return fail("udp", err)
	}
	inheritable(udpI)
	udpD, portD, _ := udpSocket()
	udpW, portW, _ := udpSocket()
	defer windows.Closesocket(udpI)
	defer windows.Closesocket(udpD)
	defer windows.Closesocket(udpW)

	// ConPTY with cmd.exe on it.
	var cinR, cinW, coutR, coutW windows.Handle
	windows.CreatePipe(&cinR, &cinW, nil, 0)
	windows.CreatePipe(&coutR, &coutW, nil, 0)
	var hpc windows.Handle
	shell := (*windows.ProcessInformation)(nil)
	if err := windows.CreatePseudoConsole(windows.Coord{X: 80, Y: 24}, cinR, coutW, 0, &hpc); err == nil {
		shell, err = startOnPty(hpc, `C:\Windows\System32\cmd.exe /q`)
		if err != nil {
			put("conpty-shell", false, err.Error())
		}
		inheritable(cinW)
		inheritable(coutR)
	} else {
		put("conpty-create", false, err.Error())
	}
	windows.CloseHandle(cinR)
	windows.CloseHandle(coutW)
	// ConPTY output must be drained or conhost blocks: the child reads
	// it while it runs; after that we close it.

	// Named pipes.
	pDef, _ := e.newPipe("default", false)
	pGr, _ := e.newPipe("granted", true)
	pGiven, _ := e.newPipe("given", false)
	pDef.serve()
	pGr.serve()
	pGiven.serve()
	gn, _ := windows.UTF16PtrFromString(pGiven.name)
	givenClient, err := windows.CreateFile(gn, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fail("given pipe client", err)
	}

	// Attributes.
	inherit := []windows.Handle{stdinR, stdoutW, udpI}
	if shell != nil {
		inherit = append(inherit, cinW, coutR)
	}
	attrs, err := windows.NewProcThreadAttributeList(6)
	if err != nil {
		return fail("attribute list", err)
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&inherit[0]), uintptr(len(inherit))*unsafe.Sizeof(inherit[0])); err != nil {
		return fail("handle list", err)
	}
	var caps securityCapabilities
	if sp.AC != "" {
		sid := e.ACSid
		if sp.AC == "ac-noprofile" {
			sid, err = deriveAppContainerSid("mosey.s16.noprofile")
			if err != nil {
				return fail("derive sid", err)
			}
		}
		caps.AppContainerSid = sid
		var capSids []windows.SIDAndAttributes
		for _, c := range sp.Caps {
			cs, err := deriveCapabilitySid(c)
			if err != nil {
				return fail("capability "+c, err)
			}
			capSids = append(capSids, windows.SIDAndAttributes{Sid: cs, Attributes: windows.SE_GROUP_ENABLED})
		}
		if len(capSids) > 0 {
			caps.Capabilities = &capSids[0]
			caps.CapabilityCount = uint32(len(capSids))
		}
		if err := attrs.Update(procThreadAttributeSecurityCapabilities, unsafe.Pointer(&caps), unsafe.Sizeof(caps)); err != nil {
			return fail("security capabilities", err)
		}
		if sp.AC == "lpac" {
			v := uint32(processCreationAllApplicationPackagesOptOut)
			if err := attrs.Update(procThreadAttributeAllAppPackagesPolicy, unsafe.Pointer(&v), 4); err != nil {
				return fail("lpac", err)
			}
		}
	}
	mit := [2]uint64{sp.Mit1, sp.Mit2}
	if sp.Mit1 != 0 || sp.Mit2 != 0 {
		size := uintptr(16)
		if sp.Mit2 == 0 {
			size = 8
		}
		if err := attrs.Update(procThreadAttributeMitigationPolicy, unsafe.Pointer(&mit[0]), size); err != nil {
			return fail("mitigation policy", err)
		}
	}
	childPol := uint32(processCreationChildProcessRestricted)
	if sp.NoChild {
		if err := attrs.Update(procThreadAttributeChildProcessPolicy, unsafe.Pointer(&childPol), 4); err != nil {
			return fail("child process policy", err)
		}
	}

	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput = stdinR
	si.StdOutput = stdoutW
	si.StdErr = stdoutW
	si.ProcThreadAttributeList = attrs.List()
	envBlock := utf16Env([]string{`SystemRoot=C:\Windows`})
	cl, _ := windows.UTF16PtrFromString(fmt.Sprintf(`"%s" child`, e.Exe))
	flags := uint32(windows.CREATE_SUSPENDED | windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.DETACHED_PROCESS)
	var pi windows.ProcessInformation
	var psa *windows.SecurityAttributes
	if sp.ProcDACL {
		// SYSTEM full; OWNER RIGHTS (which replaces the owner's implicit
		// READ_CONTROL and WRITE_DAC) only SYNCHRONIZE and
		// PROCESS_QUERY_LIMITED_INFORMATION. Our own handle from
		// CreateProcess keeps full access.
		sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;0x101000;;;OW)")
		if err != nil {
			return fail("process DACL", err)
		}
		psa = &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	}
	t0 := time.Now()
	if sp.Token != "" {
		tok, err := e.restrictedToken(sp.Token)
		if err != nil {
			return fail("token", err)
		}
		err = windows.CreateProcessAsUser(tok, nil, cl, psa, nil, true, flags, &envBlock[0], nil, &si.StartupInfo, &pi)
		tok.Close()
		if err != nil {
			return fail("CreateProcessAsUser", err)
		}
	} else {
		err := windows.CreateProcess(nil, cl, psa, nil, true, flags, &envBlock[0], nil, &si.StartupInfo, &pi)
		if err == windows.ERROR_ENVVAR_NOT_FOUND {
			// An AppContainer child needs the profile variables, which
			// CreateProcess rewrites to point into the container's own
			// folder (measured: ERROR_ENVVAR_NOT_FOUND without them).
			put("env-minimal", false, err.Error())
			envBlock = utf16Env(e.profileEnv())
			err = windows.CreateProcess(nil, cl, psa, nil, true, flags, &envBlock[0], nil, &si.StartupInfo, &pi)
		}
		if err != nil {
			return fail("CreateProcess", err)
		}
	}
	created := time.Since(t0)
	windows.CloseHandle(stdinR)
	windows.CloseHandle(stdoutW)
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)

	var job windows.Handle
	if sp.Job {
		job, err = newJob()
		if err == nil {
			err = windows.AssignProcessToJobObject(job, pi.Process)
		}
		if err != nil {
			windows.TerminateProcess(pi.Process, 1)
			return fail("job", err)
		}
		defer windows.CloseHandle(job)
	}

	// Duplicate handles into the suspended child.
	handles := map[string]uint64{"udp-inherit": uint64(udpI)}
	if shell != nil {
		handles["conin"], handles["conout"] = uint64(cinW), uint64(coutR)
	}
	var dupU, dupP windows.Handle
	if err := windows.DuplicateHandle(windows.CurrentProcess(), udpD, pi.Process, &dupU, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		put("dup-udp", false, err.Error())
	} else {
		handles["udp-dup"] = uint64(dupU)
	}
	if err := windows.DuplicateHandle(windows.CurrentProcess(), givenClient, pi.Process, &dupP, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		put("dup-npipe", false, err.Error())
	} else {
		handles["npipe-client"] = uint64(dupP)
	}
	var info windows.WSAProtocolInfo
	wsaProto := ""
	if err := windows.WSADuplicateSocket(udpW, pi.ProcessId, &info); err != nil {
		put("wsaduplicatesocket", false, err.Error())
	} else {
		wsaProto = base64.StdEncoding.EncodeToString(unsafe.Slice((*byte)(unsafe.Pointer(&info)), unsafe.Sizeof(info)))
	}

	cfg := childCfg{
		Name: sp.Name, Mode: sp.Mode, Tag: sp.Tag, Handles: handles, WSAProto: wsaProto, Paths: paths,
		Pipes:     map[string]string{"default": pDef.name, "granted": pGr.name},
		ParentUDP: e.udpLn.LocalAddr().(*net.UDPAddr).Port, ParentTCP: e.tcpLn.Addr().(*net.TCPAddr).Port,
		LanIP: e.LanIP, Remote: e.Remote, RemoteUDP: e.RemoteUDP, RemoteTCP: e.RemoteTCP,
		SleeperPID: e.sleepI, ParentPID: uint32(os.Getpid()), Magic: e.magic,
	}
	line, _ := json.Marshal(cfg)
	t1 := time.Now()
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		return fail("resume", err)
	}
	var w uint32
	windows.WriteFile(stdinW, append(line, '\n'), &w, nil)
	windows.WriteFile(stdinW, []byte("pipe-test-data\n"), &w, nil)

	// A same-user process outside the sandbox (us, through a fresh
	// handle) tries to read the child's memory and to take its handles.
	// Under SSH we hold SeDebugPrivilege (elevated), which skips the DACL;
	// the desktop run is the one that counts.
	if h, err := windows.OpenProcess(windows.PROCESS_VM_READ|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pi.ProcessId); err != nil {
		put("peer-open-child-vmread", false, err.Error())
	} else {
		var v uint64
		var n uintptr
		err := windows.ReadProcessMemory(h, uintptr(unsafe.Pointer(&magicVar)), (*byte)(unsafe.Pointer(&v)), 8, &n)
		put("peer-open-child-vmread", err == nil, fmt.Sprint("ReadProcessMemory: ", err))
		windows.CloseHandle(h)
	}
	if h, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, pi.ProcessId); err != nil {
		put("peer-open-child-duphandle", false, err.Error())
	} else {
		put("peer-open-child-duphandle", true, "")
		windows.CloseHandle(h)
	}

	// Feed the given sockets from the parent while the child runs.
	stopFeed := make(chan struct{})
	go func() {
		for {
			for _, p := range []int{portI, portD, portW} {
				e.udpLn.WriteToUDP([]byte("to-child"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: p})
			}
			select {
			case <-stopFeed:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()

	// Read the child's results.
	lines := make(chan string)
	go func() {
		r := bufio.NewReader(handleReader(stdoutR))
		for {
			s, err := r.ReadString('\n')
			if s != "" {
				lines <- s
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()
	timeout := time.After(120 * time.Second)
	firstLine := time.Duration(0)
	var other []string
read:
	for {
		select {
		case s, ok := <-lines:
			if !ok {
				break read
			}
			var r result
			if json.Unmarshal([]byte(s), &r) == nil && r.Test != "" {
				if r.Test == "go-starts" {
					firstLine = time.Since(t1)
				}
				res = append(res, r)
			} else {
				other = append(other, strings.TrimSpace(s))
			}
		case <-timeout:
			put("timeout", false, "child ran over 120 s; terminated")
			windows.TerminateProcess(pi.Process, 99)
			break read
		}
	}
	close(stopFeed)
	windows.WaitForSingleObject(pi.Process, 10000)
	var code uint32
	windows.GetExitCodeProcess(pi.Process, &code)
	detail := fmt.Sprintf("exit 0x%x; create %v; resume to first result %v", code, created.Round(time.Microsecond), firstLine.Round(time.Microsecond))
	if len(other) > 0 {
		o := strings.Join(other, " | ")
		if len(o) > 400 {
			o = o[:400]
		}
		detail += "; other output: " + o
	}
	put("exit", code == 0 || (sp.Mode == "crash" && code == 3), detail)
	if sp.Mode == "crash" {
		// What a supervisor's respawn costs: from CreateProcess to the new
		// instance's first datagram on the inherited socket.
		if at := e.when(sp.Tag); !at.IsZero() {
			put("respawn-latency", true, at.Sub(t0).Round(time.Microsecond).String())
		} else {
			put("respawn-latency", false, "no datagram")
		}
		return res
	}

	// What really arrived.
	time.Sleep(300 * time.Millisecond)
	for _, s := range []string{"udp-inherit", "udp-dup", "udp-wsadup", "new-udp"} {
		for _, where := range []string{"loopback", "lan"} {
			tag := sp.Name + "/" + s + "/" + where
			put("arrived:"+s+"/"+where, e.seen(tag), "")
		}
	}
	for _, where := range []string{"loopback", "lan"} {
		put("arrived:new-tcp/"+where, e.seen(sp.Name+"/new-tcp/"+where), "")
	}
	put("arrived:npipe-default", pDef.result() == "npipe-default", "")
	put("arrived:npipe-granted", pGr.result() == "npipe-granted", "")
	put("arrived:npipe-given", pGiven.result() == "npipe-given", "")

	// Tidy up what we made.
	windows.CloseHandle(givenClient)
	for _, p := range []*pipeServer{pDef, pGr, pGiven} {
		windows.CloseHandle(p.h)
	}
	windows.CloseHandle(stdinW)
	windows.CloseHandle(stdoutR)
	if shell != nil {
		windows.TerminateProcess(shell.Process, 0) // ours
		windows.CloseHandle(shell.Process)
		windows.CloseHandle(shell.Thread)
	}
	if hpc != 0 {
		windows.ClosePseudoConsole(hpc)
	}
	windows.CloseHandle(cinW)
	windows.CloseHandle(coutR)
	return res
}

// profileEnv is the smallest environment found to start an AppContainer
// child: the user-profile variables, plus SystemRoot.
func (e *env) profileEnv() []string {
	var v []string
	for _, k := range []string{"SystemRoot", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP"} {
		v = append(v, k+"="+os.Getenv(k))
	}
	return v
}

// handleReader reads a pipe handle with ReadFile. Not os.NewFile: its
// finalizer would close the handle a second time after we close it,
// and by then the number may belong to a later run's socket or pipe
// (measured: a later spec's UDP socket became "not a socket", and a
// later child's results were cut short).
type handleReader windows.Handle

func (h handleReader) Read(p []byte) (int, error) {
	var n uint32
	if err := windows.ReadFile(windows.Handle(h), p, &n, nil); err != nil {
		if err == windows.ERROR_BROKEN_PIPE {
			return int(n), io.EOF
		}
		return int(n), err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

func utf16Env(vars []string) []uint16 {
	var b []uint16
	for _, v := range vars {
		u, _ := windows.UTF16FromString(v)
		b = append(b, u...)
	}
	return append(b, 0)
}

func startOnPty(hpc windows.Handle, cmdline string) (*windows.ProcessInformation, error) {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&hpc)), unsafe.Sizeof(hpc)); err != nil {
		return nil, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	// Null std handles, or a console child inherits the parent's
	// redirected ones and writes past the pseudoconsole (measured under
	// SSH: cmd's banner came out on the SSH session).
	si.Flags = windows.STARTF_USESTDHANDLES
	si.ProcThreadAttributeList = attrs.List()
	cl, _ := windows.UTF16PtrFromString(cmdline)
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, cl, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &si.StartupInfo, &pi); err != nil {
		return nil, err
	}
	return &pi, nil
}

func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var li windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	li.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_DIE_ON_UNHANDLED_EXCEPTION
	li.BasicLimitInformation.ActiveProcessLimit = 1
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&li)), uint32(unsafe.Sizeof(li))); err != nil {
		return 0, err
	}
	ui := windows.JOBOBJECT_BASIC_UI_RESTRICTIONS{UIRestrictionsClass: 0xff}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui))); err != nil {
		return 0, err
	}
	return job, nil
}

// makeAllowedDir makes the one directory a child may write: granted to
// the AppContainer SID, the logon SID (for the restricted token), and
// labelled low.
func (e *env) makeAllowedDir(dir string) error {
	sddl := "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;" + e.UserSid.String() + ")"
	if e.ACSid != nil {
		sddl += "(A;OICI;FA;;;" + e.ACSid.String() + ")"
	}
	if e.LogonSid != nil {
		sddl += "(A;OICI;FA;;;" + e.LogonSid.String() + ")"
	}
	sddl += "(A;OICI;FA;;;RC)S:(ML;OICI;NW;;;LW)"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	p, _ := windows.UTF16PtrFromString(dir)
	if err := windows.CreateDirectory(p, &sa); err != nil {
		return fmt.Errorf("CreateDirectory: %w", err)
	}
	// The label in the SDDL above is not applied by CreateDirectory
	// (measured: icacls showed none, and a low-IL child was denied), so
	// set it explicitly.
	sacl, _, err := sd.SACL()
	if err != nil {
		return fmt.Errorf("SACL: %w", err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.LABEL_SECURITY_INFORMATION, nil, nil, nil, sacl); err != nil {
		return fmt.Errorf("setting the low label: %w", err)
	}
	return nil
}
