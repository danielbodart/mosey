package hostlist

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestParseSkipsEmptyLinesAndKeepsTheFirstOfANameThatComesAgain(t *testing.T) {
	got, err := Parse([]byte("b\n\na\nb\nc"))
	if err != nil || !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Fatalf("Parse = %q, %v", got, err)
	}
}

func TestParseRefusesTheWholeFileForOneBadLine(t *testing.T) {
	for _, bad := range []string{"a\n b\n", "a\nu@h\n", "a\n-oX\n", "a\r\n", "a\nb;c\n", "\xff\xfe\n"} {
		if got, err := Parse([]byte(bad)); err == nil || got != nil {
			t.Errorf("Parse(%q) = %q, %v; want a refusal", bad, got, err)
		}
	}
}

func TestParseRefusesAFileOverItsBounds(t *testing.T) {
	if _, err := Parse(make([]byte, MaxFile+1)); err == nil {
		t.Error("a file over MaxFile was accepted")
	}
	var many []string
	for i := range MaxNames + 1 {
		many = append(many, "h"+strconv.Itoa(i))
	}
	if _, err := Parse(Format(many)); err == nil {
		t.Error("a file of more than MaxNames names was accepted")
	}
}

func TestWithDropsTheOldestNamesToStayWithinTheBounds(t *testing.T) {
	var full []string
	for i := range MaxNames {
		full = append(full, "h"+strconv.Itoa(i))
	}
	out := With(full, "new")
	if len(out) != MaxNames || out[0] != full[1] || out[len(out)-1] != "new" {
		t.Fatalf("With on a full list gave %d names, first %q, last %q", len(out), out[0], out[len(out)-1])
	}
	long := strings.Repeat("x", 250)
	var big []string
	for i := range 260 {
		big = append(big, long[:240]+strconv.Itoa(i))
	}
	out = With(big, long)
	if n := len(Format(out)); n > MaxFile || out[len(out)-1] != long {
		t.Fatalf("With gave a file of %d bytes, last %q", n, out[len(out)-1])
	}
	if got := With([]string{"a", "b"}, "a"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("With of a name that is there gave %q", got)
	}
}

func TestListPutsLocalhostFirstAndEachNameOnce(t *testing.T) {
	got := List([]string{"box", "localhost", "dan-mac"}, []string{"dan-mac", "web", "box"})
	want := []string{"localhost", "box", "dan-mac", "web"}
	if !slices.Equal(got, want) {
		t.Fatalf("List = %q, want %q", got, want)
	}
}

func TestAddWritesTheHostOnceAndLoadReadsItBack(t *testing.T) {
	dir := t.TempDir()
	for _, h := range []string{"box", "dan-mac", "box"} {
		if err := Add(dir, h); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Load(dir)
	if err != nil || !slices.Equal(got, []string{"box", "dan-mac"}) {
		t.Fatalf("Load = %q, %v", got, err)
	}
	fi, err := os.Stat(Path(dir))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the hosts file's mode is %v, %v; want 0600", fi.Mode(), err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "mosey", ".hosts-*"))
	if len(left) != 0 {
		t.Fatalf("Add left %q", left)
	}
}

func TestAddLeavesARefusedFileAsItIs(t *testing.T) {
	dir := t.TempDir()
	p := Path(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	const bad = "box\nnot a host\n"
	if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Add(dir, "new"); err == nil {
		t.Fatal("Add on a refused file gave no error")
	}
	if b, _ := os.ReadFile(p); string(b) != bad {
		t.Fatalf("Add changed a refused file to %q", b)
	}
}

func TestAddRefusesANameThatIsNotAHost(t *testing.T) {
	dir := t.TempDir()
	if err := Add(dir, "u@h"); err == nil {
		t.Fatal("Add took u@h")
	}
	if _, err := os.Stat(Path(dir)); !os.IsNotExist(err) {
		t.Fatalf("Add of a bad name made the file: %v", err)
	}
}

func TestLoadWithNoStateDirectoryOrNoFileGivesNoNames(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		if got, err := Load(dir); err != nil || got != nil {
			t.Errorf("Load(%q) = %q, %v", dir, got, err)
		}
	}
}

func TestLoadRefusesAFIFOWithNoWait(t *testing.T) {
	dir := t.TempDir()
	p := Path(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip("no FIFO here:", err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("Load read a FIFO")
	}
}
