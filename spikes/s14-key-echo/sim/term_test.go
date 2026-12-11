package sim

import (
	"strings"
	"testing"

	"github.com/danielbodart/mosey/internal/screen"
)

func rowText(g *screen.Grid, y int) string {
	var b strings.Builder
	for _, c := range g.Row(y) {
		if c.Text == "" {
			b.WriteByte(' ')
		} else {
			b.WriteString(c.Text)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func TestTheTermEchoesPrintableKeysEnterAndBackspace(t *testing.T) {
	term := NewTerm(10, 3)
	term.Write([]byte("abc"))
	term.Write([]byte{keyBackspace, 'd', keyEnter, 'e'})
	term.Sync()
	g := term.Grid()
	if got := rowText(g, 0); got != "abd" {
		t.Errorf("row 0 is %q, want abd", got)
	}
	if got := rowText(g, 1); got != "e" {
		t.Errorf("row 1 is %q, want e", got)
	}
	if g.Cursor.X != 1 || g.Cursor.Y != 1 {
		t.Errorf("cursor at %d,%d, want 1,1", g.Cursor.X, g.Cursor.Y)
	}
}

func TestALineThatScrollsOffTheTopEntersTheHistory(t *testing.T) {
	term := NewTerm(10, 3)
	term.Seq(5)
	term.Sync()
	g := term.Grid()
	if g.History.Next != 3 {
		t.Fatalf("history holds %d lines, want 3", g.History.Next)
	}
	if got := rowText(g, 0); got != "4" {
		t.Errorf("row 0 is %q, want 4", got)
	}
	if got := strings.TrimSpace(cellsText(g.History.Lines[0])); got != "1" {
		t.Errorf("the first history line is %q, want 1", got)
	}
}

func cellsText(cs []screen.Cell) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(c.Text)
	}
	return b.String()
}

// TestTheVersionThatCountsAKeyShowsIt is the check the client makes
// incrementally: it reads the echo count from each screen it receives, in
// place of searching the screen for the key. The server writes the key
// and the count into the same version, so the screen that counts a key
// shows it.
func TestTheVersionThatCountsAKeyShowsIt(t *testing.T) {
	term := NewTerm(80, 24)
	server := term.Grid()
	client := screen.NewGrid(0, 0)
	sent := screen.NewGrid(0, 0)
	typed := ""
	for i, k := range []byte("hello world") {
		term.Write([]byte{k})
		typed += string(k)
		server.EchoApplied = uint64(i + 1)
		term.Sync()
		if err := client.Apply(server.Diff(sent)); err != nil {
			t.Fatal(err)
		}
		sent = server.Clone()
		if client.EchoApplied != uint64(i+1) {
			t.Fatalf("the client counts %d keys, want %d", client.EchoApplied, i+1)
		}
		if got := rowText(client, 0); got != strings.TrimRight(typed, " ") || client.Cursor.X != len(typed) {
			t.Fatalf("the screen that counts %d keys shows %q, want %q", i+1, got, typed)
		}
	}
}
