// Command json is one of four programs that measure binary size (S13
// FINDINGS, "Encoding"): each reads a batch on stdin, applies it to an
// empty state and writes the state's diff back. base does the same with
// no decoder, so the difference from base is the codec's size.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/a2ui"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/ajson"
)

func main() {
	in, _ := io.ReadAll(os.Stdin)
	s := a2ui.NewSurfaces()
	ms, err := ajson.DecodeJSONL(in)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if err := s.ApplyAll(ms); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	diff := s.Messages(a2ui.NewSurfaces())
	os.Stdout.Write(ajson.EncodeJSONL(diff))
}
