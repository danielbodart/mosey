package theme

import (
	"bytes"
	"encoding/json"
	"testing"
)

// FuzzParse holds the theme file's parser (ui.md §7.2, §16) to these
// invariants. Parse does not change its input. A refused file gives no
// theme; Parse keeps no state, so nothing else can change. An accepted
// file gives a theme whose JSON reads back to the same theme, and to the
// same bytes on a second round. Each token of the file with a value, of
// any type, is written in a form that reads back as that value. Each
// token that moseygui draws with and that the file gives as a value
// draws as that value: no reference or built-in token wins over it.
func FuzzParse(f *testing.F) {
	f.Add(Builtin().AppendJSON(nil))
	f.Add([]byte(`{"color":{"$type":"color","primary":{"$value":"{color.a}"},"a":{"$value":"{color.primary}"}}}`))
	f.Add([]byte(`{"color":{"$type":"color","primary":{"$value":{"colorSpace":"srgb","components":[1,0.5,0],"alpha":0.5,"hex":"#ff8000"}}}}`))
	f.Add([]byte(`{"spacing":{"$type":"dimension","pad":{"$value":{"value":0.5,"unit":"rem"}},"1":{"$value":"6px"}},"radius":{"button":{"$value":"{spacing.1}"}}}`))
	f.Add([]byte(`{"typography":{"title":{"weight":{"$type":"fontWeight","$value":"semi-bold"}}},"$description":"d"}`))
	f.Add([]byte(`{"dracula":{"purple":{"$type":"color","$value":"#01020304"}},"terminal":{"ansi":{"3":{"$type":"color","$value":"{dracula.purple}"}}}}`))
	f.Add([]byte(`{"spacing":{"pad":{"x":{"$type":"dimension","$value":"1px"}}}}`))
	f.Add([]byte(`{"color":{"$type":"color","focus":{"$value":"#ffb95c"},"outline-variant":{"$value":"{color.focus}"}},"shell":{"mint":{"$type":"color","$value":"#000000"}}}`))
	f.Add([]byte(`{"radius":{"$type":"dimension","window":{"$value":"0px"},"row":{"$value":"{size.row}"}},"border":{"focus":{"$type":"dimension","$value":"0.25rem"}},"size":{"row":{"$type":"dimension","$value":"{spacing.gap}"}}}`))
	f.Add([]byte(`{"x":{"$type":"number","$value":0.18},"y":{"$type":"duration","$value":{"value":150,"unit":"ms"}},"z":{"$type":"duration","$value":"0.5s"}}`))
	f.Add([]byte(`{"font":{"$type":"fontFamily","ui":{"$value":"system-ui"},"terminal":{"$value":"JetBrains Mono"}},"bar":{"button":{"shape":{"$type":"shape","$value":"circle"}}}}`))
	f.Add([]byte(`{"a":{"$type":"number","$value":-1e308},"b":{"$type":"number","$value":"{a}"},"c":{"$type":"duration","$value":"10s"},"d":{"$type":"shape","$value":"{bar.button.shape}"}}`))
	f.Add([]byte(`{"effect":{"glow":{"$type":"number","steps":{"$value":3},"alpha":{"$value":"{state.selected.alpha}"}}},"chip":{"padding":{"x":{"$type":"number","$value":0}}}}`))
	f.Fuzz(func(t *testing.T, file []byte) {
		in := bytes.Clone(file)
		th, err := Parse(bytes.NewReader(file))
		if !bytes.Equal(in, file) {
			t.Fatal("Parse changed its input")
		}
		if err != nil {
			if th != nil {
				t.Fatal("a refused file gave a theme")
			}
			return
		}
		b := th.AppendJSON(nil)
		th2, err := Parse(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("the JSON of an accepted theme is refused: %v\n%s\n%s", err, file, b)
		}
		if *th2 != *th {
			t.Fatalf("the JSON of an accepted theme reads as another theme\n%s\n%s", file, b)
		}
		if b2 := th2.AppendJSON(nil); !bytes.Equal(b, b2) {
			t.Fatalf("the JSON changed on a second round\n%s\n%s", b, b2)
		}
		toks, err := ParseTokens(bytes.NewReader(file))
		if err != nil {
			t.Fatalf("Parse accepts a file whose tokens are refused: %v", err)
		}
		for p, tok := range toks {
			if tok.Ref != "" {
				continue
			}
			v, err := json.Marshal(jsonValue(tok.Type, tok.Value))
			if err != nil {
				t.Fatalf("%s: writing %v: %v", p, tok.Value, err)
			}
			back, err := ParseTokens(bytes.NewReader([]byte(`{"x":{"$type":"` + tok.Type.String() + `","$value":` + string(v) + `}}`)))
			if err != nil || back["x"].Value != tok.Value {
				t.Fatalf("%s is %v, written as %s, and reads back as %v (%v)", p, tok.Value, v, back["x"].Value, err)
			}
		}
		for _, k := range known {
			if tok, ok := toks[k.path]; ok && tok.Ref == "" && k.get(th) != tok.Value {
				t.Fatalf("%s is %v in the file, and draws as %v", k.path, tok.Value, k.get(th))
			}
		}
	})
}
