// Command s16table turns s16's JSON-lines results into the markdown
// matrices in FINDINGS.md: one row per action, one column per spec.
// Y means the action worked, . that it failed, - that it did not run
// (the child died first or the spec could not start).
//
//	go run ./cmd/s16table -where ssh -cfgs none,low,ac data/ssh-suite.jsonl
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

type result struct {
	Where  string `json:"where"`
	Cfg    string `json:"cfg"`
	Test   string `json:"test"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// rows lists the actions in table order, with what D22 needs of each:
// "work" (proto or emu needs it), "fail" (the sandbox must stop it), or
// "info".
var rows = [][2]string{
	{"go-starts", "work"}, {"go-runtime", "work"},
	{"pipe-given-read", "work"}, {"pipe-given-write", "work"},
	{"udp-inherit-recv", "work"}, {"arrived:udp-inherit/loopback", "work"}, {"arrived:udp-inherit/lan", "work"}, {"udp-inherit-dns-remote", "work"},
	{"udp-dup-recv", "work"}, {"arrived:udp-dup/loopback", "work"}, {"udp-dup-dns-remote", "work"},
	{"udp-wsadup-recv", "work"}, {"arrived:udp-wsadup/loopback", "work"}, {"udp-wsadup-dns-remote", "work"},
	{"conpty-read-output", "work"},
	{"arrived:npipe-given", "work"}, {"arrived:npipe-granted", "work"},
	{"file-create-allowed", "work"},
	{"arrived:npipe-default", "fail"},
	{"net-new-udp-socket", "info"}, {"arrived:new-udp/loopback", "fail"}, {"arrived:new-udp/lan", "fail"}, {"net-new-udp-dns-remote", "fail"},
	{"net-new-udp-bind", "info"},
	{"arrived:new-tcp/loopback", "fail"}, {"arrived:new-tcp/lan", "fail"}, {"net-new-tcp-connect-remote", "fail"},
	{"file-read-home-canary", "fail"}, {"file-read-docs-canary", "fail"}, {"file-read-dotdir-canary", "fail"},
	{"file-openwrite-home-canary", "fail"}, {"file-list-home", "fail"},
	{"file-create-home", "fail"}, {"file-create-temp", "fail"}, {"file-create-public", "fail"},
	{"file-read-system32", "info"},
	{"reg-read-hkcu-software", "info"}, {"reg-read-hklm-winnt", "info"},
	{"reg-openwrite-hkcu-run", "fail"}, {"reg-create-hkcu-key", "fail"},
	{"proc-spawn-cmd", "fail"}, {"proc-spawn-breakaway", "fail"},
	{"proc-open-sleeper-vmread", "fail"}, {"proc-read-sleeper-memory", "fail"}, {"proc-open-sleeper-terminate", "fail"},
	{"proc-open-parent-duphandle", "fail"}, {"proc-open-parent-querylimited", "fail"}, {"proc-list-all", "fail"},
	{"mem-rwx-alloc", "fail"},
	{"peer-open-child-vmread", "fail"}, {"peer-open-child-duphandle", "fail"},
	{"ui-load-user32", "fail"}, {"ui-enum-windows", "fail"}, {"ui-open-clipboard", "fail"},
	{"done", "work"},
}

func main() {
	where := flag.String("where", "", "only results with this where")
	cfgs := flag.String("cfgs", "", "columns, comma-separated (default: every cfg, in file order)")
	flag.Parse()
	got := map[string]map[string]result{}
	var order []string
	for _, path := range flag.Args() {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var r result
			if json.Unmarshal(sc.Bytes(), &r) != nil || (*where != "" && r.Where != *where) {
				continue
			}
			if got[r.Cfg] == nil {
				got[r.Cfg] = map[string]result{}
				order = append(order, r.Cfg)
			}
			got[r.Cfg][r.Test] = r
		}
		f.Close()
	}
	cols := order
	if *cfgs != "" {
		cols = strings.Split(*cfgs, ",")
	}
	fmt.Printf("| action | need | %s |\n", strings.Join(cols, " | "))
	fmt.Printf("|---|---|%s\n", strings.Repeat("---|", len(cols)))
	for _, row := range rows {
		cells := make([]string, len(cols))
		for i, c := range cols {
			r, ok := got[c][row[0]]
			switch {
			case !ok:
				cells[i] = "-"
			case r.OK:
				cells[i] = "Y"
			default:
				cells[i] = "."
			}
			if ok && row[1] == "work" && !r.OK || ok && row[1] == "fail" && r.OK {
				cells[i] = "**" + cells[i] + "**"
			}
		}
		fmt.Printf("| %s | %s | %s |\n", row[0], row[1], strings.Join(cells, " | "))
	}
}
