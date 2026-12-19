package client

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadLineGivesTheLineWithoutItsEnd(t *testing.T) {
	for in, want := range map[string]string{"abc\n": "abc", "abc\r\n": "abc", "\n": "", "a\nb\n": "a"} {
		got, err := readLine(iotest.OneByteReader(strings.NewReader(in)), 8)
		if err != nil || string(got) != want {
			t.Errorf("%q: %q, %v, want %q", in, got, err, want)
		}
	}
	got, err := readLine(strings.NewReader("abc"), 8)
	if !errors.Is(err, io.EOF) || string(got) != "abc" {
		t.Errorf("no newline: %q, %v", got, err)
	}
	got, err = readLine(strings.NewReader("123456789\n"), 8)
	if !errors.Is(err, errTooLong) || string(got) != "12345678" {
		t.Errorf("over the bound: %q, %v", got, err)
	}
	got, err = readLine(strings.NewReader("12345678\n"), 8)
	if err != nil || string(got) != "12345678" {
		t.Errorf("at the bound: %q, %v", got, err)
	}
}
