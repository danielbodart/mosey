package bootstrap

import (
	"bytes"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/danielbodart/mosey/internal/screen"
	"github.com/danielbodart/mosey/internal/sshconfig"
)

func sampleSessionLine() SessionLine {
	return SessionLine{
		AttachProtocol: 1, SessionID: [16]byte{0x0f, 0x3a, 1, 2, 3},
		Name:      "quiet-heron",
		Started:   time.Unix(1794650000, 0),
		State:     SessionDetached,
		Since:     time.Unix(1794651234, 0),
		Peer:      netip.MustParseAddrPort("[2001:db8::7]:50123"),
		Holder:    [8]byte{1, 2, 3, 4, 5, 6, 7, 8},
		HasHolder: true,
	}
}

func TestASessionLineRoundTripsInEveryState(t *testing.T) {
	for _, st := range []SessionState{SessionNew, SessionAttached, SessionDetached} {
		for _, peer := range []netip.AddrPort{{}, netip.MustParseAddrPort("192.0.2.7:50000"), netip.MustParseAddrPort("[2001:db8::1]:1")} {
			s := sampleSessionLine()
			s.State, s.Peer, s.HasHolder = st, peer, peer.IsValid()
			line := MarshalSessionLine(s)
			got, err := ParseSessionLine(line)
			if err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			if got.AttachProtocol != 1 || got.SessionID != s.SessionID || !got.Started.Equal(s.Started) ||
				!got.Since.Equal(s.Since) || got.State != s.State || got.Peer != s.Peer ||
				got.Name != s.Name || got.HasHolder != s.HasHolder || got.HasHolder && got.Holder != s.Holder {
				t.Fatalf("%q parsed as %+v, not %+v", line, got, s)
			}
		}
	}
}

func TestTheLongestSessionLineFitsItsBound(t *testing.T) {
	s := sampleSessionLine()
	s.AttachProtocol = 255
	s.Started, s.Since = time.Unix(999999999999, 0), time.Unix(999999999999, 0)
	s.State = SessionDetached
	s.Peer = netip.MustParseAddrPort("[ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe]:65535")
	s.Name = strings.Repeat("n", MaxSessionName)
	s.Command = strings.Repeat("é", MaxStartText/2)
	s.Cwd = "~/" + strings.Repeat("d", MaxCwd-2)
	s.Foreground = strings.Repeat("f", MaxForeground)
	s.PeerHost = maxHost
	s.Status = longestStatus
	s.Title = strings.Repeat("t", MaxTitle)
	line := MarshalSessionLine(s)
	// 2248 with a 5-digit number (§9.2.1); 255 is three.
	if len(line) != 2248-2 || len(line) > MaxSessionLine {
		t.Fatalf("%d bytes, not the 2246 §9.2.1 derives for aproto 255, or over %d", len(line), MaxSessionLine)
	}
	if got, err := ParseSessionLine(line); err != nil || got.Command != s.Command || got.Cwd != s.Cwd || got.Foreground != s.Foreground || got.PeerHost != maxHost ||
		got.Status != s.Status || got.Title != s.Title {
		t.Fatalf("%+v, %v", got, err)
	}
}

// A session started with a command says so in its greeting, as an
// optional critical field, so that a plain `mosey HOST COMMAND` can find
// it again (§9.2.1).
func TestAGreetingCarriesTheCommandOnlyWhenTheSessionHasOne(t *testing.T) {
	s := sampleSessionLine()
	without := string(MarshalSessionLine(s))
	if want := "MOSEY-SESSION 1 !holder=AQIDBAUGBwg !name=quiet-heron peer=[2001:db8::7]:50123 !sid=DzoBAgMAAAAAAAAAAAAAAA since=1794651234 started=1794650000 !state=detached\n"; without != want {
		t.Fatalf("%q, want %q", without, want)
	}
	s.Command = "claude --resume\tü"
	with := MarshalSessionLine(s)
	if want := addField(without, "!cmd=Y2xhdWRlIC0tcmVzdW1lCcO8"); string(with) != want {
		t.Fatalf("%q, want %q", with, want)
	}
	got, err := ParseSessionLine(with)
	if err != nil || got.Command != s.Command || got.Name != s.Name || got.Holder != s.Holder {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestASessionLineThatBreaksARuleIsRefused(t *testing.T) {
	good := string(MarshalSessionLine(sampleSessionLine()))
	set := func(key, word string) string { return setField(t, good, key, word) }
	cases := map[string]string{
		"no LF":                    strings.TrimSuffix(good, "\n"),
		"CR":                       strings.Replace(good, "\n", "\r\n", 1),
		"double space":             strings.Replace(good, " ", "  ", 1),
		"unknown state":            set("state", "!state=gone"),
		"leading zero":             set("started", "started=01794650000"),
		"13-digit time":            set("started", "started=1794650000000"),
		"zoned peer":               set("peer", "peer=[fe80::1%eth0]:50123"),
		"port 0":                   set("peer", "peer=[2001:db8::7]:0"),
		"mapped peer":              set("peer", "peer=[::ffff:192.0.2.1]:50123"),
		"a dash peer":              set("peer", "peer=-"),
		"short session id":         set("sid", "!sid=DzoB"),
		"another magic":            strings.Replace(good, "MOSEY-SESSION", "MOSEY-SESSIONS", 1),
		"a positional word":        strings.Replace(good, "\n", " x\n", 1),
		"bad name":                 set("name", "!name=-heron"),
		"short holder":             set("holder", "!holder=AQID"),
		"no name":                  set("name", ""),
		"no sid":                   set("sid", ""),
		"no state":                 set("state", ""),
		"no since":                 set("since", ""),
		"no started":               set("started", ""),
		"state unmarked":           set("state", "state=detached"),
		"holder unmarked":          set("holder", "holder=AQIDBAUGBwg"),
		"peer marked":              set("peer", "!peer=[2001:db8::7]:50123"),
		"no aproto":                strings.Replace(good, "MOSEY-SESSION 1 ", "MOSEY-SESSION ", 1),
		"aproto 0":                 strings.Replace(good, "MOSEY-SESSION 1 ", "MOSEY-SESSION 0 ", 1),
		"aproto over 255":          strings.Replace(good, "MOSEY-SESSION 1 ", "MOSEY-SESSION 256 ", 1),
		"aproto zero-led":          strings.Replace(good, "MOSEY-SESSION 1 ", "MOSEY-SESSION 01 ", 1),
		"an attach range":          strings.Replace(good, "MOSEY-SESSION 1 ", "MOSEY-SESSION 1-1 ", 1),
		"a dash command":           addField(good, "!cmd=-"),
		"a command with a newline": addField(good, "!cmd="+b64.EncodeToString([]byte("a\nb"))),
		"a command with an escape": addField(good, "!cmd="+b64.EncodeToString([]byte("a\x1b[2J"))),
		"a command not utf-8":      addField(good, "!cmd="+b64.EncodeToString([]byte("a\xff"))),
		"a command over 1024":      addField(good, "!cmd="+b64.EncodeToString(bytes.Repeat([]byte("a"), MaxStartText+1))),
		"a padded command":         addField(good, "!cmd=YQ=="),
		"an unmarked command":      addField(good, "cmd=YQ"),
		"two commands":             addField(addField(good, "!cmd=YQ"), "!cmd=YQ"),
	}
	for name, line := range cases {
		if _, err := ParseSessionLine([]byte(line)); !errors.Is(err, ErrBadLine) {
			t.Errorf("%s: %q gave %v", name, line, err)
		}
	}
}

// The greeting of a session of another attach protocol is read in full,
// so a launcher can name it and refuse it with both numbers (§9.2 step 5);
// whether it is attachable is the launcher's, not the parser's.
func TestAGreetingOfAnotherAttachProtocolStillParses(t *testing.T) {
	s := sampleSessionLine()
	s.AttachProtocol = 2
	got, err := ParseSessionLine(MarshalSessionLine(s))
	if err != nil || got.AttachProtocol != 2 || got.Name != s.Name {
		t.Fatalf("%+v %v", got, err)
	}
}

// A greeting is open like every line (versioning.md §7): an unknown field
// changes nothing, and an unknown critical one is refused, but with every
// known field still read and Unknown set, so the launcher can name the
// session it will not attach (§9.2 step 5).
func TestAGreetingWithAnUnknownCriticalFieldIsNamedButRefused(t *testing.T) {
	s := sampleSessionLine()
	s.Command = "ls"
	good := string(MarshalSessionLine(s))
	same := func(a, b SessionLine) bool { return bytes.Equal(MarshalSessionLine(a), MarshalSessionLine(b)) }
	for _, f := range unknownFields {
		got, err := ParseSessionLine([]byte(addField(good, f)))
		if err != nil || !same(got, s) || got.Unknown != "" {
			t.Errorf("with %s: %+v, %v", f, got, err)
		}
		got, err = ParseSessionLine([]byte(addField(good, "!"+f)))
		var ce *CriticalError
		k := f[:strings.IndexByte(f, '=')]
		if !errors.As(err, &ce) || ce.Key != k || got.Unknown != k || !same(got, s) {
			t.Errorf("with !%s: %+v, %v", f, got, err)
		}
	}
}

func TestTheListRoleRunsServeEqualsList(t *testing.T) {
	s := SSH{Destination: "far", Server: "mosey", Role: RoleList}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if got, want := s.RemoteCommand(), "exec /bin/sh -c 'exec mosey --serve=list'"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	s.Role = "spawner"
	var u *UsageError
	if err := s.Check(); !errors.As(err, &u) {
		t.Fatalf("role spawner: %v", err)
	}
}

// -kill runs --serve=kill NAME, and only with a name that needs no
// quoting (§9.5); -list takes no name.
func TestTheKillRoleRunsServeEqualsKillWithTheName(t *testing.T) {
	s := SSH{Destination: "far", Server: "mosey", Role: RoleKill, RoleArg: "quiet-heron"}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if got, want := s.RemoteCommand(), "exec /bin/sh -c 'exec mosey --serve=kill quiet-heron'"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	var u *UsageError
	for _, bad := range []SSH{
		{Destination: "far", Role: RoleKill, RoleArg: "a'b"},
		{Destination: "far", Role: RoleKill, RoleArg: ""},
		{Destination: "far", Role: RoleKill, RoleArg: "x;reboot"},
		{Destination: "far", Role: RoleList, RoleArg: "work"},
	} {
		if err := bad.Check(); !errors.As(err, &u) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// R3's background reconnect asks the Transport for batch mode, so it
// never puts a question (§9.2.2); nothing else does.
func TestOnlyABatchBootstrapRunsSSHInBatchMode(t *testing.T) {
	for _, batch := range []bool{false, true} {
		r := &recorder{}
		SSH{Destination: "far", Server: "mosey", Batch: batch, Transport: r}.Command(t.Context(), sshconfig.Resolved{})
		if len(r.reqs) != 1 || r.reqs[0].Batch != batch {
			t.Errorf("batch %v: %+v", batch, r.reqs)
		}
	}
}

func sampleListLine() ListLine {
	return ListLine{Name: "quiet-heron", State: SessionDetached, Since: time.Unix(1794651234, 0)}
}

// A list line round-trips, and its longest form fits its bound (§9.4).
func TestAListLineRoundTripsAndFitsItsBound(t *testing.T) {
	longest := ListLine{Name: strings.Repeat("n", 32), State: SessionDetached, Since: time.Unix(999999999999, 0)}
	for _, l := range []ListLine{sampleListLine(), longest} {
		line := MarshalListLine(l)
		got, err := ParseListLine(line)
		if err != nil || got.Name != l.Name || got.State != l.State || !got.Since.Equal(l.Since) {
			t.Errorf("%q: %+v, %v", line, got, err)
		}
	}
	if got := string(MarshalListLine(sampleListLine())); got != "MOSEY-LIST 1 name=quiet-heron since=1794651234 state=detached\n" {
		t.Errorf("%q", got)
	}
	longest.Command = strings.Repeat("é", MaxStartText/2)
	longest.Cwd = strings.Repeat("ü", MaxCwd/2)
	longest.Foreground = strings.Repeat("f", MaxForeground)
	longest.Peer = netip.MustParseAddrPort("[ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe]:65535")
	longest.PeerHost = maxHost
	longest.Status = longestStatus
	longest.Title = strings.Repeat("t", MaxTitle)
	line := MarshalListLine(longest)
	if got, err := ParseListLine(line); err != nil || got != longest {
		t.Errorf("%+v, %v", got, err)
	}
	// 2173 with a 5-digit number (§9.4); this one has one digit.
	if n := len(line); n != 2173-4 || n > MaxListLine {
		t.Errorf("the longest list line is %d bytes, §9.4 says 2169 for number 1", n)
	}
}

// A session's command is listed as an optional field (§9.4).
func TestAListLineCarriesTheCommandOnlyWhenTheSessionHasOne(t *testing.T) {
	l := sampleListLine()
	l.Command = "claude"
	if got := string(MarshalListLine(l)); got != "MOSEY-LIST 1 cmd=Y2xhdWRl name=quiet-heron since=1794651234 state=detached\n" {
		t.Errorf("%q", got)
	}
	if got, err := ParseListLine(MarshalListLine(l)); err != nil || got != l {
		t.Errorf("%+v, %v", got, err)
	}
}

// A hostile server's list line that would put anything but its grammar
// on the terminal is refused (§9.4, D9).
func TestAListLineThatBreaksARuleIsRefused(t *testing.T) {
	good := string(MarshalListLine(sampleListLine()))
	set := func(key, word string) string { return setField(t, good, key, word) }
	for name, line := range map[string]string{
		"an escape in the name":    set("name", "name=quiet\x1b[2Jheron"),
		"a name over 32":           set("name", "name="+strings.Repeat("q", 33)),
		"a state not a word":       set("state", "state=Dead"),
		"another version":          strings.Replace(good, "MOSEY-LIST 1", "MOSEY-LIST 2", 1),
		"a bidi control":           set("name", "name=quiet‮heron"),
		"a positional word":        strings.Replace(good, "\n", " 0.214.20261114\n", 1),
		"a long line":              addField(good, "zz="+strings.Repeat("9", MaxListLine)),
		"no LF":                    strings.TrimSuffix(good, "\n"),
		"a leading zero":           set("since", "since=01794651234"),
		"another magic":            strings.Replace(good, "MOSEY-LIST", "MOSEY-LISTS", 1),
		"no name":                  set("name", ""),
		"no state":                 set("state", ""),
		"no since":                 set("since", ""),
		"a dash name":              set("name", "name=-"),
		"a marked name":            set("name", "!name=quiet-heron"),
		"a dash command":           addField(good, "cmd=-"),
		"an escape in the command": addField(good, "cmd="+b64.EncodeToString([]byte("claude\x1b]0;pwned\x07"))),
		"a C1 in the command":      addField(good, "cmd="+b64.EncodeToString([]byte("claude\u009b2J"))),
		"a newline in the command": addField(good, "cmd="+b64.EncodeToString([]byte("a\rb"))),
		"a command not utf-8":      addField(good, "cmd="+b64.EncodeToString([]byte("\xc0\xaf"))),
		"a command over 1024":      addField(good, "cmd="+b64.EncodeToString(bytes.Repeat([]byte("a"), MaxStartText+1))),
		"a command, not canonical": addField(good, "cmd=YR"),
		"an escape in the cwd":     addField(good, "cwd="+b64.EncodeToString([]byte("~/x\x1b[2J"))),
		"a tab in the cwd":         addField(good, "cwd="+b64.EncodeToString([]byte("~/a\tb"))),
		"a cwd over 192":           addField(good, "cwd="+b64.EncodeToString(bytes.Repeat([]byte("a"), MaxCwd+1))),
		"a newline in fg":          addField(good, "fg="+b64.EncodeToString([]byte("vim\n"))),
		"an fg over 48":            addField(good, "fg="+b64.EncodeToString(bytes.Repeat([]byte("a"), MaxForeground+1))),
		"an fg not utf-8":          addField(good, "fg="+b64.EncodeToString([]byte("\xff"))),
		"an empty fg":              addField(good, "fg="),
		"a zoned peer":             addField(good, "peer=[fe80::1%eth0]:50123"),
		"a peer port 0":            addField(good, "peer=[2001:db8::7]:0"),
		"a mapped peer":            addField(good, "peer=[::ffff:192.0.2.1]:50123"),
		"a dash peer":              addField(good, "peer=-"),
		"a marked peer":            addField(good, "!peer=192.0.2.7:50000"),
		"a status not a word":      addField(good, "status=as1eep"),
		"a status over 16 letters": addField(good, "status="+strings.Repeat("a", 17)),
		"an app with no status":    addField(good, "status-app=cargo"),
		"progress with no status":  addField(good, "status-progress=40"),
		"progress for done":        addField(addField(good, "status=done"), "status-progress=40"),
		"progress over 100":        addField(addField(good, "status=working"), "status-progress=101"),
		"progress of 4 digits":     addField(addField(good, "status=working"), "status-progress=1000"),
		"progress with a zero":     addField(addField(good, "status=working"), "status-progress=040"),
		"a negative progress":      addField(addField(good, "status=working"), "status-progress=-1"),
		"an empty app":             addField(addField(good, "status=working"), "status-app="),
		"an app with a slash":      addField(addField(good, "status=working"), "status-app=a/b"),
		"an app over 32":           addField(addField(good, "status=working"), "status-app="+strings.Repeat("a", 33)),
		"an escape in the title":   addField(good, "title="+b64.EncodeToString([]byte("x\x1b]0;pwned\x07"))),
		"a C1 in the title":        addField(good, "title="+b64.EncodeToString([]byte("x\u009b2J"))),
		"a title over 128":         addField(good, "title="+b64.EncodeToString(bytes.Repeat([]byte("a"), MaxTitle+1))),
		"a title not utf-8":        addField(good, "title="+b64.EncodeToString([]byte("\xff"))),
		"an empty title":           addField(good, "title="),
		"a marked title":           addField(good, "!title=eA"),
	} {
		if _, err := ParseListLine([]byte(line)); !errors.Is(err, ErrBadLine) {
			t.Errorf("%s: %q gave %v", name, line, err)
		}
	}
}

// longestStatus is a status summary with each field at its longest.
var longestStatus = ProgramStatus{State: screen.StatusBlocked, Progress: 100, HasProgress: true, App: strings.Repeat("a", screen.MaxStatusApp)}

// A session's title and program status are optional, non-critical fields
// of both the greeting and the list line, so an older reader skips them
// and a newer one reads a line without them (§9.2.1, §9.4).
func TestTheTitleAndStatusRoundTripAndAreOptional(t *testing.T) {
	for _, st := range []ProgramStatus{
		{},
		{State: screen.StatusDone},
		{State: screen.StatusIdle, App: "claude"},
		{State: screen.StatusWorking, Progress: 0, HasProgress: true},
		{State: screen.StatusWorking, Progress: 40, HasProgress: true, App: "cargo"},
		longestStatus,
	} {
		for _, title := range []string{"", "✳ Fix the list", "dan@blade: ~"} {
			s := sampleSessionLine()
			s.Status, s.Title = st, title
			if got, err := ParseSessionLine(MarshalSessionLine(s)); err != nil || got.Status != st || got.Title != title {
				t.Errorf("%q: %+v, %v", MarshalSessionLine(s), got, err)
			}
			l := sampleListLine()
			l.Status, l.Title = st, title
			if got, err := ParseListLine(MarshalListLine(l)); err != nil || got != l {
				t.Errorf("%q: %+v, %v", MarshalListLine(l), got, err)
			}
		}
	}
	l := sampleListLine()
	l.Status = ProgramStatus{State: screen.StatusBlocked, Progress: 7, HasProgress: true, App: "claude"}
	l.Title = "hi"
	if got := string(MarshalListLine(l)); got != "MOSEY-LIST 1 name=quiet-heron since=1794651234 state=detached status=blocked status-app=claude status-progress=7 title=aGk\n" {
		t.Errorf("%q", got)
	}
	// What breaks a rule is left out, never written: a progress for a
	// state that has none, or an app off the grammar.
	l.Status = ProgramStatus{State: screen.StatusDone, Progress: 7, HasProgress: true, App: "a b"}
	l.Title = ""
	if got := string(MarshalListLine(l)); got != "MOSEY-LIST 1 name=quiet-heron since=1794651234 state=detached status=done\n" {
		t.Errorf("%q", got)
	}
}

// checkProgram is the fuzz targets' check of an accepted status and
// title: each part keeps §9.2.1's rules.
func checkProgram(t *testing.T, st ProgramStatus, title string) {
	t.Helper()
	if title != "" && (!referenceText(title, false) || len(title) > MaxTitle) {
		t.Fatalf("accepted title %q", title)
	}
	// An unknown state has State 0, and may have a progress (§9.2.1).
	switch {
	case st.State == 0 && !st.Unknown && st != ProgramStatus{},
		st.Unknown && st.State != 0,
		st.State > screen.StatusError,
		st.App != "" && !screen.ValidStatusApp(st.App),
		st.HasProgress && (st.Progress < 0 || st.Progress > 100 || !st.Unknown && st.State != screen.StatusWorking && st.State != screen.StatusBlocked),
		!st.HasProgress && st.Progress != 0:
		t.Fatalf("accepted status %+v", st)
	}
}

func FuzzParseListLine(f *testing.F) {
	f.Add(MarshalListLine(sampleListLine()))
	withStatus := sampleListLine()
	withStatus.Status, withStatus.Title = longestStatus, "✳ Fix the list"
	f.Add(MarshalListLine(withStatus))
	f.Add([]byte("MOSEY-LIST 1 name=a since=1 state=new status=done status-progress=1 title=aGk\n"))
	f.Add([]byte("MOSEY-LIST 1 name=a since=1 state=new zz=dev\n"))
	f.Add([]byte("MOSEY-LIST 1 name=a since=1 state=asleep status=paused status-app=a status-progress=3\n"))
	f.Add([]byte("MOSEY-LIST 1 name=a since=1 state=new !zz=dev\n"))
	withCommand := sampleListLine()
	withCommand.Command = "claude --resume\tü"
	f.Add(MarshalListLine(withCommand))
	withCommand.Foreground, withCommand.Cwd = "claude", "~/Projects/mosey"
	withCommand.Peer = netip.MustParseAddrPort("100.64.1.2:41234")
	f.Add(MarshalListLine(withCommand))
	withCommand.PeerHost = "desktop"
	f.Add(MarshalListLine(withCommand))
	f.Add([]byte("MOSEY-LIST 1 name=a peer=127.0.0.1:1 peer-host=-x since=1 state=new\n"))
	f.Add([]byte("MOSEY-LIST 1 name=a peer-host=desktop since=1 state=new\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		l, err := ParseListLine(line)
		if err != nil {
			if !errors.Is(err, ErrBadLine) {
				t.Fatalf("an error that is not ErrBadLine: %v", err)
			}
			return
		}
		if len(line) > MaxListLine {
			t.Fatalf("accepted %d bytes", len(line))
		}
		// A peer-host that is not a valid claim, or has no peer beside
		// it, is dropped: the line is then canonical without it.
		// A word of a later release reads as unknown, and is left out of
		// the round trip: the line is checked with a known word in its
		// place, which reads the same but for that word.
		kl, known := l, withoutBadHost(line, "peer-host", true)
		if kl.State == SessionUnknown {
			kl.State, known = SessionNew, withKnownWord(known, "state", "new")
		}
		if kl.Status.Unknown {
			kl.Status.Unknown, kl.Status.State, known = false, screen.StatusWorking, withKnownWord(known, "status", "working")
		}
		fuzzLine(t, known, MaxListLine, listMagic, false, listSpec, ParseListLine, MarshalListLine, kl)
		checkPeerHost(t, l.Peer, l.PeerHost)
		for i := 0; i < len(l.Name); i++ {
			if l.Name[i] <= ' ' || l.Name[i] > '~' {
				t.Fatalf("accepted a name with byte 0x%02x: %q", l.Name[i], line)
			}
		}
		if !ValidSessionName(l.Name) {
			t.Fatalf("accepted name %q", l.Name)
		}
		if l.Peer.IsValid() && (l.Peer.Port() == 0 || l.Peer.Addr().Zone() != "" || l.Peer.Addr().Is4In6() || l.Peer.Addr().IsUnspecified()) {
			t.Fatalf("accepted peer %s", l.Peer)
		}
		if l.Command != "" && !referenceText(l.Command, true) {
			t.Fatalf("accepted command %q", l.Command)
		}
		checkDescription(t, l.Foreground, l.Cwd)
		checkProgram(t, l.Status, l.Title)
	})
}

func FuzzParseSessionLine(f *testing.F) {
	f.Add(MarshalSessionLine(sampleSessionLine()))
	withStatus := sampleSessionLine()
	withStatus.Status, withStatus.Title = ProgramStatus{State: screen.StatusWorking, Progress: 40, HasProgress: true, App: "cargo"}, "build"
	f.Add(MarshalSessionLine(withStatus))
	f.Add([]byte(strings.Replace(string(MarshalSessionLine(withStatus)), "status=working", "status=paused", 1)))
	n := sampleSessionLine()
	n.State, n.Peer, n.HasHolder = SessionNew, netip.AddrPort{}, false
	f.Add(MarshalSessionLine(n))
	n.Command = "sh -c 'echo $((6*7))'\tü"
	f.Add(MarshalSessionLine(n))
	n.Foreground, n.Cwd = "vim", "/srv/ü"
	f.Add(MarshalSessionLine(n))
	h := sampleSessionLine()
	h.PeerHost = "blade"
	f.Add(MarshalSessionLine(h))
	f.Add([]byte(addField(string(MarshalSessionLine(n)), "peer-host=blade")))
	f.Add([]byte(addField(string(MarshalSessionLine(sampleSessionLine())), "peer-host=a_b")))
	f.Add([]byte(addField(string(MarshalSessionLine(n)), "later=1")))
	f.Add([]byte(addField(string(MarshalSessionLine(n)), "!later=1")))
	f.Add([]byte("MOSEY-SESSION 1.2.3 and more\n"))
	f.Add([]byte("MOSEY-SESSION 1 a0=0 !name=0 !sid=000000000000000000000A since=0 started=0 !state=new\n"))
	f.Fuzz(func(t *testing.T, line []byte) {
		s, err := ParseSessionLine(line)
		var ce *CriticalError
		if errors.As(err, &ce) {
			// Refused, but named: every known field read, Unknown its key.
			if s.Unknown != ce.Key || !ValidSessionName(s.Name) {
				t.Fatalf("refused %q as %v with %+v", line, err, s)
			}
			return
		}
		if err != nil {
			if !errors.Is(err, ErrBadLine) {
				t.Fatalf("an error that is not ErrBadLine: %v", err)
			}
			return
		}
		checkPeerHost(t, s.Peer, s.PeerHost)
		// As in the list line, a bad peer-host is dropped.
		ks, known := s, withoutBadHost(line, "peer-host", true)
		if ks.Status.Unknown {
			ks.Status.Unknown, ks.Status.State, known = false, screen.StatusWorking, withKnownWord(known, "status", "working")
		}
		fuzzLine(t, known, MaxSessionLine, sessionMagic, true, sessionSpec,
			func(b []byte) (SessionLine, error) {
				s, err := ParseSessionLine(b)
				if s.Unknown != "" && err == nil {
					t.Fatalf("Unknown %q set on an accepted line", s.Unknown)
				}
				return s, err
			}, MarshalSessionLine, ks)
		if s.Peer.IsValid() && (s.Peer.Port() == 0 || s.Peer.Addr().Zone() != "" || s.Peer.Addr().Is4In6()) {
			t.Fatalf("accepted peer %s", s.Peer)
		}
		if s.AttachProtocol < 1 || s.AttachProtocol > 255 {
			t.Fatalf("accepted attach protocol %d", s.AttachProtocol)
		}
		if !ValidSessionName(s.Name) {
			t.Fatalf("accepted name %q", s.Name)
		}
		if s.Command != "" && !referenceText(s.Command, true) || len(line) > MaxSessionLine {
			t.Fatalf("accepted command %q in %d bytes", s.Command, len(line))
		}
		checkDescription(t, s.Foreground, s.Cwd)
		checkProgram(t, s.Status, s.Title)
	})
}

// -list's output is read past a login shell's chatter, keeps only lines
// that parse, and stops at MaxListed (§9.4).
func TestReadListKeepsOnlyListLinesThatParse(t *testing.T) {
	good := MarshalListLine(sampleListLine())
	out := append([]byte("motd\r\nwelcome \x1b[31mred\x1b[0m\n"), good...)
	out = append(out, "MOSEY-LIST 1 name=bad\x1bname since=1 state=detached\n"...)
	out = append(out, MarshalListLine(ListLine{Name: "other", State: SessionNew, Since: time.Unix(1, 0)})...)
	rows, dropped := ReadList(out)
	if len(rows) != 2 || dropped != 1 || rows[0].Name != "quiet-heron" || rows[1].Name != "other" {
		t.Fatalf("%+v, dropped %d", rows, dropped)
	}
	many := bytes.Repeat(good, MaxListed+3)
	if rows, dropped := ReadList(many); len(rows) != MaxListed || dropped != 3 {
		t.Errorf("%d rows, %d dropped", len(rows), dropped)
	}
}

func FuzzReadList(f *testing.F) {
	f.Add(append([]byte("noise\n"), MarshalListLine(sampleListLine())...))
	f.Add([]byte("MOSEY-LIST 1 name=a since=1 state=new zz=v\nMOSEY-LIST 1 name=- state=- v"))
	f.Add([]byte("MOSEY-LIST 1 cmd=Y2xhdWRl name=a since=1 state=new\nMOSEY-LIST 1 name=b since=2 state=detached\n"))
	f.Fuzz(func(t *testing.T, out []byte) {
		rows, _ := ReadList(out)
		if len(rows) > MaxListed {
			t.Fatalf("%d rows", len(rows))
		}
		for _, r := range rows {
			if len(r.Name) > MaxSessionName ||
				r.Name != "" && !ValidSessionName(r.Name) ||
				r.Command != "" && !referenceText(r.Command, true) {
				t.Fatalf("row %+v", r)
			}
			checkProgram(t, r.Status, r.Title)
		}
	})
}

// checkDescription is the fuzz targets' check of an accepted fg and cwd
// against the reference: no control character, tab included, and within
// their bounds (§9.2.1).
func checkDescription(t *testing.T, fg, cwd string) {
	t.Helper()
	if fg != "" && (!referenceText(fg, false) || len(fg) > MaxForeground) {
		t.Fatalf("accepted foreground %q", fg)
	}
	if cwd != "" && (!referenceText(cwd, false) || len(cwd) > MaxCwd) {
		t.Fatalf("accepted cwd %q", cwd)
	}
}

// What runs in a session and where are optional, non-critical fields of
// both the greeting and the list line, so an older reader skips them and
// a newer one reads a line without them (§9.2.1, §9.4).
func TestTheForegroundAndCwdRoundTripAndAreOptional(t *testing.T) {
	s := sampleSessionLine()
	s.Foreground, s.Cwd = "claude", "~/Projects/mosey"
	line := MarshalSessionLine(s)
	if !bytes.Contains(line, []byte(" cwd=")) || !bytes.Contains(line, []byte(" fg=Y2xhdWRl ")) {
		t.Errorf("%q", line)
	}
	if got, err := ParseSessionLine(line); err != nil || got.Foreground != s.Foreground || got.Cwd != s.Cwd {
		t.Errorf("%+v, %v", got, err)
	}
	l := sampleListLine()
	l.Foreground, l.Cwd = s.Foreground, s.Cwd
	if got, err := ParseListLine(MarshalListLine(l)); err != nil || got != l {
		t.Errorf("%+v, %v", got, err)
	}
	if bytes.Contains(MarshalListLine(sampleListLine()), []byte("fg=")) || bytes.Contains(MarshalSessionLine(sampleSessionLine()), []byte("cwd=")) {
		t.Error("an unknown foreground or cwd was written")
	}
}

// A session's peer is an optional, non-critical field of the list line (§9.4).
func TestTheListLinePeerRoundTripsAndIsOptional(t *testing.T) {
	l := sampleListLine()
	if bytes.Contains(MarshalListLine(l), []byte("peer=")) {
		t.Error("an unknown peer was written")
	}
	for _, peer := range []string{"127.0.0.1:50000", "100.64.1.2:41234", "[2001:db8::7]:50123"} {
		l.Peer = netip.MustParseAddrPort(peer)
		line := MarshalListLine(l)
		if !bytes.Contains(line, []byte(" peer="+peer+" ")) {
			t.Errorf("%q", line)
		}
		if got, err := ParseListLine(line); err != nil || got != l {
			t.Errorf("%+v, %v", got, err)
		}
	}
}

// withKnownWord is line with the value of its field key, unknown to the
// parser, replaced by word, which it knows.
func withKnownWord(line []byte, key, word string) []byte {
	words := strings.Split(strings.TrimSuffix(string(line), "\n"), " ")
	for i, w := range words {
		if strings.HasPrefix(w, key+"=") {
			words[i] = key + "=" + word
		}
	}
	return []byte(strings.Join(words, " ") + "\n")
}

// A state or a status word of a later release is unknown, never a
// refusal: the list and the greeting's status only describe (§9.2.1,
// §9.4; Dan, 2026-12-06: "map an unknown word to unknown"). The app and
// a progress of 0 to 100 beside an unknown status are kept.
func TestAWordOfALaterReleaseIsUnknownNotRefused(t *testing.T) {
	l, err := ParseListLine([]byte("MOSEY-LIST 1 name=a since=1 state=asleep status=paused status-app=cargo status-progress=40\n"))
	if err != nil {
		t.Fatal(err)
	}
	if l.State != SessionUnknown || !l.Status.Unknown || l.Status.App != "cargo" || !l.Status.HasProgress || l.Status.Progress != 40 {
		t.Fatalf("%+v", l)
	}
	g := sampleSessionLine()
	line := strings.Replace(string(MarshalSessionLine(g)), " title=", " status=paused status-app=cargo title=", 1)
	if !strings.Contains(line, "status=paused") {
		line = strings.Replace(line, "\n", " status=paused status-app=cargo\n", 1)
	}
	s, err := ParseSessionLine([]byte(line))
	if err != nil || !s.Status.Unknown || s.Status.App != "cargo" {
		t.Fatalf("%q: %+v, %v", line, s.Status, err)
	}
}
