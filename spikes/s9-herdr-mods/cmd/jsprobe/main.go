// jsprobe asks goja to compile every shipped herdr mod, first as the file
// is, then after esbuild has turned its ES module syntax into CommonJS. It
// then tries, in goja, each regular expression the mods use, and the
// built-ins they call that are not ES5. It prints what fails.
//
//	go run ./cmd/jsprobe [-defaults ~/Projects/herdrdev/herdr-app/defaults]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

func main() {
	home, _ := os.UserHomeDir()
	defaults := flag.String("defaults", filepath.Join(home, "Projects/herdrdev/herdr-app/defaults"), "herdr-app's defaults folder")
	flag.Parse()

	files, _ := filepath.Glob(filepath.Join(*defaults, "mods/*/*.js"))
	sort.Strings(files)
	var rawFail, cjsFail int
	regexes := map[string]bool{}
	reLit := regexp.MustCompile(`/(?:\\.|\[(?:\\.|[^\]])*\]|[^/\n\\\[])+/[dgimsuy]*`)
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			fmt.Println(err)
			continue
		}
		name, _ := filepath.Rel(*defaults, f)
		if _, err := goja.Compile(name, string(src), false); err != nil {
			rawFail++
			fmt.Printf("raw   %-36s %s\n", name, firstLine(err.Error()))
		}
		out := api.Transform(string(src), api.TransformOptions{Format: api.FormatCommonJS, Loader: api.LoaderJS, Target: api.ESNext, Sourcefile: name})
		if len(out.Errors) > 0 {
			fmt.Printf("esbuild %-34s %s\n", name, out.Errors[0].Text)
			continue
		}
		if _, err := goja.Compile(name, string(out.Code), false); err != nil {
			cjsFail++
			fmt.Printf("cjs   %-36s %s\n", name, firstLine(err.Error()))
		}
		for _, m := range reLit.FindAllString(string(src), -1) {
			if strings.Contains(m, "\\p{") || strings.HasSuffix(m, "/u") || strings.HasSuffix(m, "/gu") {
				regexes[m] = true
			}
		}
	}
	fmt.Printf("\n%d files: %d fail as written, %d fail after esbuild to CommonJS\n\n", len(files), rawFail, cjsFail)

	vm := goja.New()
	var res []string
	for r := range regexes {
		res = append(res, r)
	}
	sort.Strings(res)
	for _, r := range res {
		_, err := vm.RunString("new RegExp(" + r + ")")
		if err != nil {
			fmt.Printf("regex FAIL %s\n      %s\n", r, firstLine(err.Error()))
		} else {
			fmt.Printf("regex ok   %s\n", r)
		}
	}

	// Compiling is not matching: goja hands a pattern that Go's regexp
	// cannot run to regexp2, which has its own idea of \p{...}. So each
	// pattern runs on titles that agents really set, in goja and in node
	// (V8, the reference), and the results must agree.
	samples := []string{
		"✦  Working", "⠋ - Thinking", "[web] login", "🔴 login", "❤️ deploy",
		"✋ waiting", "⏳ slow", "[ ! ] Codex", "[ . ] Codex", "~/src/app", "/usr/bin",
		"✳ Claude Code", "· fix tests", "«quoted»", "日本語 title", "１２３ wide",
		"#️⃣ hash", "👍🏽 ok", "🇬🇧 flag", "a b c", "é", "  spaces  ",
	}
	script := "var out = [];\nvar samples = " + jsonString(samples) + ";\n"
	for _, r := range res {
		script += "out.push(samples.map(function (s) { var re = " + r + "; return [s.replace(re, '<>'), re.test(s)]; }));\n"
	}
	script += "JSON.stringify(out)"
	gv, err := goja.New().RunString(script)
	if err != nil {
		fmt.Println("regex run in goja:", err)
	} else {
		node := exec.Command(nodeBin(), "-e", "console.log(eval("+jsonString(script)+"))")
		nout, err := node.Output()
		if err != nil {
			fmt.Println("node (the reference) did not run:", err)
		} else {
			var g, n [][][2]any
			json.Unmarshal([]byte(gv.String()), &g)
			json.Unmarshal(nout, &n)
			agree := 0
			for i := range res {
				for j := range samples {
					if fmt.Sprint(g[i][j]) != fmt.Sprint(n[i][j]) {
						fmt.Printf("regex DIFFERS %s on %q: goja %v, node %v\n", res[i], samples[j], g[i][j], n[i][j])
					} else {
						agree++
					}
				}
			}
			fmt.Printf("regex: goja agrees with node on %d of %d (pattern, sample) pairs\n", agree, len(res)*len(samples))
		}
	}

	// Built-ins the mods call, each with a check of its result.
	checks := []string{
		`[1,2,3].at(-1) === 3`,
		`Object.fromEntries([["a",1]]).a === 1`,
		`[[1],[2]].flat().length === 2`,
		`[1,2].flatMap(x => [x,x]).length === 4`,
		`"a-b".replaceAll("-", "+") === "a+b"`,
		`structuredClone({a:1}).a === 1`,
		`typeof Date.now() === "number"`,
		`new Intl.DateTimeFormat("en").format(new Date(0)).length > 0`,
		`new Date(0).toLocaleTimeString().length > 0`,
		`"x".localeCompare("y") < 0`,
		`(() => { try { throw 1 } catch { return true } })()`,
		`(() => { class A { x = 1; #y = 2; static z = 3; get y() { return this.#y } }; return new A().y === 2 && A.z === 3 })()`,
		`({a:{b:1}})?.a?.b === 1 && (null ?? 2) === 2`,
		`(() => { let a = null; a ??= 3; return a === 3 })()`,
		`typeof Promise.allSettled === "function"`,
		`typeof queueMicrotask === "function"`,
		`typeof setTimeout === "function"`,
		`typeof TextEncoder === "function"`,
		`typeof AbortController === "function"`,
		`(async () => 1)() instanceof Promise`,
		`(() => { const s = new Set([1]); return s.has(1) })()`,
		`Array.from({length: 2}, (_, i) => i).length === 2`,
		`Number.isFinite(1) && Math.sign(-2) === -1`,
		`"abc".padStart(5).length === 5`,
		`[3,1,2].toSorted !== undefined`,
		`[1].findLast(x => x) === 1`,
		`Object.groupBy !== undefined`,
	}
	fmt.Println()
	for _, c := range checks {
		v, err := vm.RunString(c)
		switch {
		case err != nil:
			fmt.Printf("builtin FAIL %s\n        %s\n", c, firstLine(err.Error()))
		case !v.ToBoolean():
			fmt.Printf("builtin FALSE %s\n", c)
		default:
			fmt.Printf("builtin ok   %s\n", c)
		}
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// nodeBin is node from mise's installs: the shim needs a version set, and
// a spike does not set one for the user.
func nodeBin() string {
	home, _ := os.UserHomeDir()
	if m, _ := filepath.Glob(filepath.Join(home, ".local/share/mise/installs/node/24*/bin/node")); len(m) > 0 {
		return m[len(m)-1]
	}
	return "node"
}
