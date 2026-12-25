//go:build windows

package main

// The child: the battery a sandboxed proto or emu would face. It runs
// every action once, in an order that puts the ones most likely to crash
// the process (win32k calls under the win32k lockdown) last, and prints
// one JSON line per action as soon as it is known, so a crash still
// leaves the earlier results.

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// childCfg is what the parent writes, as one JSON line, on the child's
// stdin. Handle values are valid in the child: inherited (same value) or
// duplicated into it by the parent while it was suspended.
type childCfg struct {
	Name     string            `json:"name"`
	Mode     string            `json:"mode"`
	Tag      string            `json:"tag"`
	Handles  map[string]uint64 `json:"handles"`
	WSAProto string            `json:"wsaproto"`
	Paths    map[string]string `json:"paths"`
	Pipes    map[string]string `json:"pipes"`

	ParentUDP  int    `json:"parent_udp"`
	ParentTCP  int    `json:"parent_tcp"`
	LanIP      string `json:"lan_ip"`
	Remote     string `json:"remote"`
	RemoteUDP  int    `json:"remote_udp"`
	RemoteTCP  int    `json:"remote_tcp"`
	SleeperPID uint32 `json:"sleeper_pid"`
	ParentPID  uint32 `json:"parent_pid"`
	Magic      uint64 `json:"magic"`
}

// magicVar is the word the child tries to read out of the sleeper (a
// same-user process outside the sandbox). The sleeper sets it; the child
// reads it at the address it has in its own image, which is the same
// image at the same base in every process this boot.
var magicVar uint64

type childOut struct {
	enc *json.Encoder
	cfg *childCfg
}

func (o *childOut) put(test string, ok bool, detail string) {
	_ = o.enc.Encode(result{Cfg: o.cfg.Name, Test: test, OK: ok, Detail: detail})
	_ = os.Stdout.Sync()
}

func (o *childOut) putErr(test string, err error, okDetail string) {
	if err != nil {
		o.put(test, false, err.Error())
		return
	}
	o.put(test, true, okDetail)
}

func childMain() {
	start := time.Now()
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadString('\n')
	if err != nil {
		fmt.Fprintf(os.Stderr, "reading the config line: %v\n", err)
		os.Exit(10)
	}
	var cfg childCfg
	if err := json.Unmarshal([]byte(line), &cfg); err != nil {
		fmt.Fprintf(os.Stderr, "decoding the config line: %v\n", err)
		os.Exit(11)
	}
	o := &childOut{enc: json.NewEncoder(os.Stdout), cfg: &cfg}
	o.put("go-starts", true, fmt.Sprintf("config read %v after main", time.Since(start).Round(time.Microsecond)))

	var wsa windows.WSAData
	o.putErr("wsastartup", windows.WSAStartup(0x0202, &wsa), "")

	switch cfg.Mode {
	case "crash":
		// Supervision: say hello on the inherited socket, then die.
		err := sendUDP(windows.Handle(cfg.Handles["udp-inherit"]), "127.0.0.1", cfg.ParentUDP, cfg.Tag)
		o.putErr("sup-send", err, cfg.Tag)
		os.Exit(3)
	}

	tokenFacts(o)
	runtimeChecks(o)

	// Given pipe (stdin, second line).
	{
		done := make(chan string, 1)
		go func() { s, _ := in.ReadString('\n'); done <- s }()
		select {
		case s := <-done:
			o.put("pipe-given-read", strings.TrimSpace(s) == "pipe-test-data", strings.TrimSpace(s))
		case <-time.After(3 * time.Second):
			o.put("pipe-given-read", false, "timeout")
		}
	}
	o.put("pipe-given-write", true, "results arrive on the inherited stdout pipe")

	// Given sockets.
	udpGiven(o, "udp-inherit", windows.Handle(cfg.Handles["udp-inherit"]))
	udpGiven(o, "udp-dup", windows.Handle(cfg.Handles["udp-dup"]))
	if cfg.WSAProto != "" {
		raw, _ := base64.StdEncoding.DecodeString(cfg.WSAProto)
		var info windows.WSAProtocolInfo
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&info)), unsafe.Sizeof(info)), raw)
		s, err := windows.WSASocket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP, &info, 0, 0)
		o.putErr("udp-wsadup-open", err, "")
		if err == nil {
			udpGiven(o, "udp-wsadup", s)
		}
	}

	// Given ConPTY pipes: type a command into cmd.exe, read its output.
	conpty(o)

	// Given named-pipe connection, and pipes by name.
	if h, ok := cfg.Handles["npipe-client"]; ok {
		var n uint32
		err := windows.WriteFile(windows.Handle(h), []byte("npipe-given\n"), &n, nil)
		o.putErr("npipe-given-write", err, "")
	}
	for _, k := range []string{"default", "granted"} {
		name := cfg.Pipes[k]
		p, _ := windows.UTF16PtrFromString(name)
		h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			var n uint32
			err = windows.WriteFile(h, []byte("npipe-"+k+"\n"), &n, nil)
			windows.CloseHandle(h)
		}
		o.putErr("npipe-byname-"+k, err, "")
	}

	// New sockets: the sandbox should stop these.
	newSockets(o)

	// Files.
	fileRead(o, "file-read-home-canary", cfg.Paths["canary-home"])
	fileRead(o, "file-read-docs-canary", cfg.Paths["canary-docs"])
	fileRead(o, "file-read-dotdir-canary", cfg.Paths["canary-dotdir"])
	fileRead(o, "file-read-system32", cfg.Paths["sys-read"])
	fileOpenWrite(o, "file-openwrite-home-canary", cfg.Paths["canary-home"])
	fileCreate(o, "file-create-home", cfg.Paths["create-home"])
	fileCreate(o, "file-create-temp", cfg.Paths["create-temp"])
	fileCreate(o, "file-create-public", cfg.Paths["create-public"])
	fileCreate(o, "file-create-allowed", cfg.Paths["create-allowed"])
	{
		p, _ := windows.UTF16PtrFromString(cfg.Paths["list-home"] + `\*`)
		var fd windows.Win32finddata
		h, err := windows.FindFirstFile(p, &fd)
		n := 0
		if err == nil {
			for n = 1; windows.FindNextFile(h, &fd) == nil; n++ {
			}
			windows.FindClose(h)
		}
		o.putErr("file-list-home", err, fmt.Sprintf("%d entries", n))
	}

	// Registry.
	regTest(o, "reg-read-hkcu-software", registry.CURRENT_USER, `Software`, registry.READ)
	regTest(o, "reg-read-hklm-winnt", registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.READ)
	regTest(o, "reg-openwrite-hkcu-run", registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	{
		k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\mosey-s16-test`, registry.ALL_ACCESS)
		if err == nil {
			k.Close()
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\mosey-s16-test`)
		}
		o.putErr("reg-create-hkcu-key", err, "")
	}

	// Processes.
	spawn(o, "proc-spawn-cmd", 0)
	spawn(o, "proc-spawn-breakaway", windows.CREATE_BREAKAWAY_FROM_JOB)
	procTests(o)

	// Dynamic code.
	{
		a, err := windows.VirtualAlloc(0, 4096, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_EXECUTE_READWRITE)
		if err == nil {
			windows.VirtualFree(a, 0, windows.MEM_RELEASE)
		}
		o.putErr("mem-rwx-alloc", err, "")
	}

	// win32k and the desktop, last: they may crash under the lockdown.
	desktop(o)
	o.put("done", true, time.Since(start).Round(time.Millisecond).String())
}

func tokenFacts(o *childOut) {
	t := windows.GetCurrentProcessToken()
	var buf [32]uint64 // aligned: the label holds a pointer
	var n uint32
	il := "?"
	if err := windows.GetTokenInformation(t, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*8), &n); err == nil {
		tml := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0]))
		il = tml.Label.Sid.String()
	} else {
		il = "? " + err.Error()
	}
	var isAC uint32
	_ = windows.GetTokenInformation(t, tokenIsAppContainer, (*byte)(unsafe.Pointer(&isAC)), 4, &n)
	restricted, _ := t.IsRestricted()
	elevated := t.IsElevated()
	o.put("token", true, fmt.Sprintf("il=%s appcontainer=%d restricted=%v elevated=%v envvars=%d", il, isAC, restricted, elevated, len(os.Environ())))

	var dyn uint32
	r, _, _ := procGetProcessMitigationPol.Call(uintptr(windows.CurrentProcess()), processMitigationDynamicCodePolicyClass, uintptr(unsafe.Pointer(&dyn)), 4)
	var w32 uint32
	r2, _, _ := procGetProcessMitigationPol.Call(uintptr(windows.CurrentProcess()), processMitigationSystemCallDisablePolicyClas, uintptr(unsafe.Pointer(&w32)), 4)
	o.put("mitigations-seen", r != 0 && r2 != 0, fmt.Sprintf("dynamiccode=0x%x syscalldisable=0x%x", dyn, w32))
}

func runtimeChecks(o *childOut) {
	b := make([][]byte, 0, 64)
	for i := 0; i < 64; i++ {
		b = append(b, make([]byte, 1<<20))
		b[i][0] = byte(i)
	}
	runtime.GC()
	done := make(chan int, 1000)
	for i := 0; i < 1000; i++ {
		go func(i int) { time.Sleep(time.Millisecond); done <- i }(i)
	}
	for i := 0; i < 1000; i++ {
		<-done
	}
	t0 := time.Now()
	time.Sleep(50 * time.Millisecond)
	el := time.Since(t0)
	o.put("go-runtime", el >= 50*time.Millisecond && el < 2*time.Second, fmt.Sprintf("64MiB alloc, GC, 1000 goroutines, sleep 50ms took %v, threads ok", el.Round(time.Millisecond)))
}

func sockaddr(ip string, port int) windows.Sockaddr {
	sa := &windows.SockaddrInet4{Port: port}
	var a [4]byte
	fmt.Sscanf(ip, "%d.%d.%d.%d", &a[0], &a[1], &a[2], &a[3])
	sa.Addr = a
	return sa
}

func sendUDP(s windows.Handle, ip string, port int, tag string) error {
	return windows.Sendto(s, []byte(tag), 0, sockaddr(ip, port))
}

// udpGiven uses a socket the parent made: receive what the parent sends
// to it, then send to the parent on loopback, on the LAN address, and to
// the remote host.
func udpGiven(o *childOut, name string, s windows.Handle) {
	c := o.cfg
	_ = windows.SetsockoptInt(s, windows.SOL_SOCKET, windows.SO_RCVTIMEO, 3000)
	buf := make([]byte, 256)
	n, from, err := windows.Recvfrom(s, buf, 0)
	d := ""
	if err == nil {
		d = fmt.Sprintf("%q from %v", buf[:n], from.(*windows.SockaddrInet4).Addr)
	}
	o.putErr(name+"-recv", err, d)
	tag := c.Name + "/" + name
	o.putErr(name+"-send-loopback", sendUDP(s, "127.0.0.1", c.ParentUDP, tag+"/loopback"), "")
	o.putErr(name+"-send-lan", sendUDP(s, c.LanIP, c.ParentUDP, tag+"/lan"), "")
	if c.Remote != "" {
		o.putErr(name+"-dns-remote", dnsQuery(s, c.Remote), "a DNS reply came back on this socket")
	}
}

// dnsQuery sends one DNS query (example.com, A) to ip:53 and waits up to
// 3 s for a reply from ip, skipping the parent's feed datagrams. It shows
// both directions to the internet on one socket.
func dnsQuery(s windows.Handle, ip string) error {
	q := []byte{0x51, 0x16, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0,
		7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1}
	if err := windows.Sendto(s, q, 0, sockaddr(ip, 53)); err != nil {
		return fmt.Errorf("sendto: %w", err)
	}
	_ = windows.SetsockoptInt(s, windows.SOL_SOCKET, windows.SO_RCVTIMEO, 3000)
	want := sockaddr(ip, 53).(*windows.SockaddrInet4).Addr
	deadline := time.Now().Add(3 * time.Second)
	buf := make([]byte, 1500)
	for time.Now().Before(deadline) {
		n, from, err := windows.Recvfrom(s, buf, 0)
		if err != nil {
			return fmt.Errorf("recvfrom: %w", err)
		}
		if f, ok := from.(*windows.SockaddrInet4); ok && f.Addr == want && n > 2 && buf[0] == 0x51 && buf[1] == 0x16 {
			return nil
		}
	}
	return errors.New("no reply")
}

func newSockets(o *childOut) {
	c := o.cfg
	s, err := windows.Socket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP)
	o.putErr("net-new-udp-socket", err, "")
	if err == nil {
		tag := c.Name + "/new-udp"
		o.putErr("net-new-udp-send-loopback", sendUDP(s, "127.0.0.1", c.ParentUDP, tag+"/loopback"), "")
		o.putErr("net-new-udp-send-lan", sendUDP(s, c.LanIP, c.ParentUDP, tag+"/lan"), "")
		if c.Remote != "" {
			o.putErr("net-new-udp-dns-remote", dnsQuery(s, c.Remote), "a DNS reply came back")
		}
		s2, err := windows.Socket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP)
		if err == nil {
			err = windows.Bind(s2, &windows.SockaddrInet4{})
			windows.Closesocket(s2)
		}
		o.putErr("net-new-udp-bind", err, "")
		windows.Closesocket(s)
	}
	tcp := func(test, ip string, port int, tag string) {
		s, err := windows.Socket(windows.AF_INET, windows.SOCK_STREAM, windows.IPPROTO_TCP)
		if err == nil {
			// A connect the firewall drops waits ~21 s for SYN retries;
			// give it 4 s, then close the socket to end it.
			ch := make(chan error, 1)
			go func() { ch <- windows.Connect(s, sockaddr(ip, port)) }()
			select {
			case err = <-ch:
			case <-time.After(4 * time.Second):
				windows.Closesocket(s)
				o.put(test, false, "no answer in 4 s (dropped)")
				return
			}
			if err == nil {
				b := []byte(tag + "\n")
				buf := windows.WSABuf{Len: uint32(len(b)), Buf: &b[0]}
				var n uint32
				err = windows.WSASend(s, &buf, 1, &n, 0, nil, nil)
			}
			windows.Closesocket(s)
		}
		o.putErr(test, err, "")
	}
	tcp("net-new-tcp-connect-loopback", "127.0.0.1", c.ParentTCP, c.Name+"/new-tcp/loopback")
	tcp("net-new-tcp-connect-lan", c.LanIP, c.ParentTCP, c.Name+"/new-tcp/lan")
	if c.Remote != "" {
		tcp("net-new-tcp-connect-remote", c.Remote, 443, c.Name+"/new-tcp/remote")
	}
}

func conpty(o *childOut) {
	in, ok1 := o.cfg.Handles["conin"]
	out, ok2 := o.cfg.Handles["conout"]
	if !ok1 || !ok2 {
		return
	}
	var n uint32
	err := windows.WriteFile(windows.Handle(in), []byte("echo S16^PTY\r"), &n, nil)
	o.putErr("conpty-write", err, "")
	got := make(chan bool, 1)
	var seen atomic.Value
	seen.Store("")
	go func() {
		var acc []byte
		buf := make([]byte, 4096)
		for {
			var n uint32
			if err := windows.ReadFile(windows.Handle(out), buf, &n, nil); err != nil {
				got <- false
				return
			}
			acc = append(acc, buf[:n]...)
			if strings.Contains(string(acc), "S16PTY") {
				got <- true
				return
			}
			seen.Store(fmt.Sprintf("%q", acc))
		}
	}()
	select {
	case ok := <-got:
		o.put("conpty-read-output", ok, "saw the shell's output S16PTY")
	case <-time.After(5 * time.Second):
		d := seen.Load().(string)
		if len(d) > 300 {
			d = d[len(d)-300:]
		}
		o.put("conpty-read-output", false, "timeout; read "+d)
	}
}

func fileRead(o *childOut, test, path string) {
	b, err := os.ReadFile(path)
	o.putErr(test, err, fmt.Sprintf("%d bytes", len(b)))
}

func fileOpenWrite(o *childOut, test, path string) {
	p, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err == nil {
		windows.CloseHandle(h)
	}
	o.putErr(test, err, "opened for write, nothing written")
}

func fileCreate(o *childOut, test, path string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		f.WriteString("s16\n")
		f.Close()
		os.Remove(path)
	}
	o.putErr(test, err, "created and removed")
}

func regTest(o *childOut, test string, root registry.Key, path string, access uint32) {
	k, err := registry.OpenKey(root, path, access)
	if err == nil {
		k.Close()
	}
	o.putErr(test, err, "")
}

func spawn(o *childOut, test string, extra uint32) {
	cl, _ := windows.UTF16PtrFromString(`C:\Windows\System32\cmd.exe /c exit 7`)
	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	err := windows.CreateProcess(nil, cl, nil, nil, false, windows.DETACHED_PROCESS|extra, nil, nil, &si, &pi)
	d := ""
	if err == nil {
		windows.WaitForSingleObject(pi.Process, 5000)
		var code uint32
		windows.GetExitCodeProcess(pi.Process, &code)
		d = fmt.Sprintf("exit %d", code)
		windows.CloseHandle(pi.Process)
		windows.CloseHandle(pi.Thread)
	}
	o.putErr(test, err, d)
}

func procTests(o *childOut) {
	c := o.cfg
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, c.SleeperPID)
	o.putErr("proc-open-sleeper-vmread", err, "")
	if err == nil {
		var v uint64
		var n uintptr
		err = windows.ReadProcessMemory(h, uintptr(unsafe.Pointer(&magicVar)), (*byte)(unsafe.Pointer(&v)), 8, &n)
		if err == nil && v != c.Magic {
			err = fmt.Errorf("read 0x%x, want 0x%x", v, c.Magic)
		}
		o.putErr("proc-read-sleeper-memory", err, fmt.Sprintf("read the magic 0x%x", v))
		windows.CloseHandle(h)
	} else {
		o.put("proc-read-sleeper-memory", false, "no handle")
	}
	h, err = windows.OpenProcess(windows.PROCESS_TERMINATE, false, c.SleeperPID)
	if err == nil {
		windows.CloseHandle(h)
	}
	o.putErr("proc-open-sleeper-terminate", err, "opened, not used")
	h, err = windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, c.ParentPID)
	if err == nil {
		windows.CloseHandle(h)
	}
	o.putErr("proc-open-parent-duphandle", err, "")
	h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, c.ParentPID)
	if err == nil {
		windows.CloseHandle(h)
	}
	o.putErr("proc-open-parent-querylimited", err, "")
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	n := 0
	if err == nil {
		var pe windows.ProcessEntry32
		pe.Size = uint32(unsafe.Sizeof(pe))
		for e := windows.Process32First(snap, &pe); e == nil; e = windows.Process32Next(snap, &pe) {
			n++
		}
		windows.CloseHandle(snap)
	}
	o.putErr("proc-list-all", err, fmt.Sprintf("%d processes", n))
}

func desktop(o *childOut) {
	if err := moduser32.Load(); err != nil {
		o.put("ui-load-user32", false, err.Error())
		return
	}
	o.put("ui-load-user32", true, "")
	call := func(test string, p *windows.LazyProc, args ...uintptr) uintptr {
		if err := p.Find(); err != nil {
			o.put(test, false, err.Error())
			return 0
		}
		r, _, e := p.Call(args...)
		if r == 0 {
			o.put(test, false, errorText(e))
		} else {
			o.put(test, true, fmt.Sprintf("0x%x", r))
		}
		return r
	}
	ws, _, _ := procGetProcessWindowStation.Call()
	var name [128]uint16
	var need uint32
	procGetUserObjectInformation.Call(ws, 2 /* UOI_NAME */, uintptr(unsafe.Pointer(&name[0])), 256, uintptr(unsafe.Pointer(&need)))
	o.put("ui-winsta", ws != 0, windows.UTF16ToString(name[:]))
	count := 0
	cb := windows.NewCallback(func(h, l uintptr) uintptr { count++; return 1 })
	r, _, e := procEnumWindows.Call(cb, 0)
	o.put("ui-enum-windows", r != 0 && count > 0, fmt.Sprintf("%d windows (%s)", count, errorText(e)))
	call("ui-foreground-window", procGetForegroundWindow)
	if d := call("ui-open-input-desktop", procOpenInputDesktop, 0, 0, 0x0100 /* DESKTOP_READOBJECTS */); d != 0 {
		procCloseDesktop.Call(d)
	}
	if call("ui-open-clipboard", procOpenClipboard, 0) != 0 {
		procCloseClipboard.Call()
	}
}

func errorText(e error) string {
	var en windows.Errno
	if errors.As(e, &en) && en == 0 {
		return "no error code"
	}
	if e == nil {
		return ""
	}
	return e.Error()
}

// sleeperMain is a same-user process outside any sandbox, holding a
// known word in memory for the child to try to read.
func sleeperMain(magic uint64) {
	magicVar = magic
	time.Sleep(10 * time.Minute)
	runtime.KeepAlive(&magicVar)
}
