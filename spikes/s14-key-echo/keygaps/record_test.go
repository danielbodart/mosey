package keygaps

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// typed is text with a password in it, typed key by key and dictated in
// whole words.
const typed = "sudo systemctl restart quietly\rcorrect horse battery staple\r" +
	"Zürich façade naïve\r\x1b[200~pasted secret text\x1b[201~\r"

func onlyDigitsTabsNewlines(b []byte) bool {
	for _, c := range b {
		if (c < '0' || c > '9') && c != '\t' && c != '\n' {
			return false
		}
	}
	return true
}

func TestARecordingHoldsNothingThatWasTyped(t *testing.T) {
	var out bytes.Buffer
	start := time.Now()
	rec, err := NewRecorder(&out, "t", start)
	if err != nil {
		t.Fatal(err)
	}
	// Key by key, as typing gives it.
	for i := range len(typed) {
		if err := rec.Record(start.Add(time.Duration(i)*90*time.Millisecond), []byte(typed[i:i+1])); err != nil {
			t.Fatal(err)
		}
	}
	// Word by word, as dictation gives it.
	for i, w := range strings.SplitAfter(typed, " ") {
		if err := rec.Record(start.Add(time.Duration(i)*time.Second), []byte(w)); err != nil {
			t.Fatal(err)
		}
	}
	// All at once.
	if err := rec.Record(start.Add(time.Minute), []byte(typed)); err != nil {
		t.Fatal(err)
	}

	got := out.Bytes()
	header := Header("t")
	if !bytes.HasPrefix(got, []byte(header)) {
		t.Fatalf("the recording does not start with the header:\n%q", got)
	}
	body := got[len(header):]
	if !onlyDigitsTabsNewlines(body) {
		t.Errorf("the record lines hold a byte other than a digit, a tab or a newline:\n%q", body)
	}
	for i := 0; i+3 <= len(typed); i++ {
		// The header is fixed text that names the columns, so the check
		// is on what the reads wrote. A run of digits, such as the "200"
		// of the paste marker, may match a time by chance: it is skipped.
		run := []byte(typed[i : i+3])
		if !onlyDigitsTabsNewlines(run) && bytes.Contains(body, run) {
			t.Errorf("the recording holds %q from the typed text", typed[i:i+3])
		}
	}
}

func TestARecordLineIsTheTimeTheSizeAndTheCounts(t *testing.T) {
	got := string(AppendLine(nil, 1234567*time.Microsecond, 7, Counts{
		Printable: 1, Enter: 2, Backspace: 3, Escape: 4, Paste: 5, PasteBytes: 6, Other: 7,
	}))
	if want := "1234567\t7\t1\t2\t3\t4\t5\t6\t7\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestALabelWithAPathOrControlCharactersIsRefused(t *testing.T) {
	for _, l := range []string{"", "../x", "a b", "a\nb", "a/b", strings.Repeat("a", 33)} {
		if _, err := NewRecorder(&bytes.Buffer{}, l, time.Now()); err == nil {
			t.Errorf("label %q was taken", l)
		}
	}
	for _, l := range []string{"typing", "dictation-2", "t_1"} {
		if !ValidLabel(l) {
			t.Errorf("label %q was refused", l)
		}
	}
}

func TestARecordingReadsBackAsItWasWritten(t *testing.T) {
	var out bytes.Buffer
	start := time.Now()
	rec, err := NewRecorder(&out, "typing", start)
	if err != nil {
		t.Fatal(err)
	}
	rec.Record(start.Add(100*time.Millisecond), []byte("ab"))
	rec.Record(start.Add(250*time.Millisecond), []byte("\r"))
	rec.Close()
	if err := rec.Record(start.Add(time.Second), []byte("x")); err == nil {
		t.Error("a closed recorder took a read")
	}
	reads, err := ParseRecording(&out)
	if err != nil {
		t.Fatal(err)
	}
	want := []Read{
		{At: 100 * time.Millisecond, Bytes: 2, Counts: Counts{Printable: 2}},
		{At: 250 * time.Millisecond, Bytes: 1, Counts: Counts{Enter: 1}},
	}
	if len(reads) != len(want) {
		t.Fatalf("got %d reads, want %d", len(reads), len(want))
	}
	for i := range want {
		if reads[i] != want[i] {
			t.Errorf("read %d: got %+v, want %+v", i, reads[i], want[i])
		}
	}
}
