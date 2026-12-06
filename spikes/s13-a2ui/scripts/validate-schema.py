# Checks S13's documents and catalog against A2UI v1.0's own JSON schemas
# (a checkout of github.com/a2ui-project/a2ui, specification/v1_0/json),
# with docs/catalog.json in the place of "catalog.json". Data only: it
# runs no A2UI code.
#
# nix shell --impure --expr 'with import <nixpkgs> {}; python3.withPackages (p: [p.jsonschema])' \
#   -c python3 scripts/validate-schema.py A2UI/specification/v1_0/json docs/catalog.json docs/*.jsonl
import json, sys, os
from jsonschema import Draft202012Validator
from referencing import Registry, Resource

spec = sys.argv[1]   # a2ui/specification/v1_0/json
catalog = sys.argv[2]
docs = sys.argv[3:]
base = "https://a2ui.org/specification/v1_0/"
reg = Registry()
for f in os.listdir(spec):
    if f.endswith(".json"):
        # Python's re has no \p{...}: XID classes become ASCII ones, which
        # only makes the check stricter.
        raw = open(os.path.join(spec, f)).read()
        raw = raw.replace(r"\\p{XID_Start}", "a-zA-Z").replace(r"\\p{XID_Continue}", r"\\w")
        d = json.loads(raw)
        reg = reg.with_resource(base + f, Resource.from_contents(d))
cat = json.load(open(catalog))
reg = reg.with_resource(base + "catalog.json", Resource.from_contents(cat))
a2r = json.load(open(os.path.join(spec, "agent_to_renderer.json")))
v = Draft202012Validator(a2r, registry=reg)
bad = 0
for p in docs:
    for i, line in enumerate(open(p)):
        if not line.strip():
            continue
        errs = list(v.iter_errors(json.loads(line)))
        for e in errs[:5]:
            print(p, i + 1, list(e.absolute_path), e.message[:300])
        bad += len(errs)
        print(p, "line", i + 1, "valid" if not errs else "INVALID")
# A negative control: an unknown component must fail.
neg = {"version": "1.0", "updateComponents": {"surfaceId": "s", "components": [{"id": "root", "component": "WebView", "url": "x"}]}}
print("negative control rejected:", bool(list(v.iter_errors(neg))))
# The catalog itself against catalog_definition.json.
cd = json.load(open(os.path.join(spec, "catalog_definition.json")))
cerrs = list(Draft202012Validator(cd, registry=reg).iter_errors(cat))
for e in cerrs[:5]:
    print("catalog:", list(e.absolute_path), e.message[:300])
print("catalog valid:", not cerrs)
sys.exit(1 if bad else 0)
