package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/danielbodart/mosey/internal/gui/galleyask"
)

func TestItAnswersMoseyguisQuestionAsGalleyWould(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("galley is a Linux program")
	}
	dir, err := os.MkdirTemp("", "fg")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	for answer, want := range map[string]bool{"ok": true, "cancel": false} {
		path := filepath.Join(dir, answer, "sock")
		l, err := listen(path)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		go serve(l, answer)
		allowed, err := galleyask.Grant(context.Background(), path, "q")
		if err != nil || allowed != want {
			t.Errorf("%s: %v, %v", answer, allowed, err)
		}
	}
}
