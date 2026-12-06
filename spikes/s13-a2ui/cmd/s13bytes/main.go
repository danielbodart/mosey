// Command s13bytes prints the bytes of each sample message in A2UI's JSON
// (the baseline), CBOR with integer keys, and mosey's TLV: raw, and as
// SSP would carry it (DEFLATE level 6 when shorter, D24).
package main

import (
	"bytes"
	"compress/flate"
	"fmt"

	"github.com/danielbodart/mosey/spikes/s13-a2ui/ajson"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/cborwire"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/samples"
	"github.com/danielbodart/mosey/spikes/s13-a2ui/tlv"
)

func deflated(b []byte) int {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.DefaultCompression)
	w.Write(b)
	w.Close()
	return min(buf.Len(), len(b))
}

func main() {
	fmt.Println("| Message | JSON | CBOR | TLV | JSON+DEFLATE | CBOR+DEFLATE | TLV+DEFLATE |")
	fmt.Println("|---|---:|---:|---:|---:|---:|---:|")
	for _, c := range samples.Cases() {
		// Each message on its own, as one would be sent: a JSON line, a
		// CBOR item, a TLV record.
		var j, cb, t []byte
		for i := range c.Msgs {
			j = append(j, ajson.EncodeJSON(&c.Msgs[i])...)
			cb = append(cb, cborwire.EncodeOne(&c.Msgs[i])...)
			t = tlv.AppendMessage(t, &c.Msgs[i])
		}
		fmt.Printf("| %s | %d | %d | %d | %d | %d | %d |\n", c.Name, len(j), len(cb), len(t), deflated(j), deflated(cb), deflated(t))
	}
}
