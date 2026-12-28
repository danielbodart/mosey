# Records what A2UI v1.0's own JSON schemas say of each test line, for
# TestTheCheckerAgreesWithA2UIsSchemas (ui.md §16, slice B), and of each
# line that proto writes to an owner (out.jsonl), for
# TestEveryActionAndErrorLineIsValidA2UI (ui.md §5.4), and of the
# capabilities line (caps.jsonl), for
# TestTheCapabilitiesLineIsValidA2UI. It is data only: it runs no A2UI
# code. Run it again when a .jsonl file here, the catalog or the
# schemas change. From internal/ui/a2ui:
#
#   nix shell --impure --expr 'with import <nixpkgs> {}; python3.withPackages (p: [p.jsonschema p.rfc3339-validator])' \
#     -c python3 -I testdata/schema/check.py testdata/a2ui ../../../docs/spec/catalog.json \
#     > testdata/schema/verdicts.txt
#
# testdata/a2ui is A2UI's specification/v1_0/json directory, at the
# commit that its README cites. catalog.json takes the place of A2UI's
# "catalog.json".
import hashlib, json, os, sys
from jsonschema import Draft202012Validator
from referencing import Registry, Resource

spec, catalog = sys.argv[1], sys.argv[2]
here = os.path.dirname(os.path.abspath(__file__))
base = "https://a2ui.org/specification/v1_0/"
reg = Registry()
for f in sorted(os.listdir(spec)):
    if f.endswith(".json"):
        # Python's re has no \p{...}: the XID classes become ASCII ones,
        # which only makes the schema stricter.
        raw = open(os.path.join(spec, f)).read()
        raw = raw.replace(r"\\p{XID_Start}", "a-zA-Z").replace(r"\\p{XID_Continue}", r"\\w")
        reg = reg.with_resource(base + f, Resource.from_contents(json.loads(raw)))
cat = json.load(open(catalog))
reg = reg.with_resource(base + "catalog.json", Resource.from_contents(cat))
messages = Draft202012Validator(json.load(open(os.path.join(spec, "agent_to_renderer.json"))), registry=reg)
definition = Draft202012Validator(json.load(open(os.path.join(spec, "catalog_definition.json"))), registry=reg)

cat_digest = hashlib.sha256(open(catalog, "rb").read()).hexdigest()[:16]
print("catalog.json", cat_digest, "valid" if definition.is_valid(cat) else "invalid")
for name in ("accept", "refuse", "stricter"):
    for i, line in enumerate(open(os.path.join(here, name + ".jsonl")), 1):
        line = line.rstrip("\n")
        digest = hashlib.sha256(line.encode()).hexdigest()[:16]
        verdict = "valid" if messages.is_valid(json.loads(line)) else "invalid"
        print(f"{name}.jsonl:{i} {digest} {verdict}")

# The lines that proto writes go to an owner, so renderer_to_agent.json
# is their schema. The format checker holds the timestamp to RFC 3339's
# date-time (rfc3339-validator), which the schema names.
from jsonschema import FormatChecker
events = Draft202012Validator(json.load(open(os.path.join(spec, "renderer_to_agent.json"))), registry=reg, format_checker=FormatChecker())
for i, line in enumerate(open(os.path.join(here, "out.jsonl")), 1):
    line = line.rstrip("\n")
    digest = hashlib.sha256(line.encode()).hexdigest()[:16]
    verdict = "valid" if events.is_valid(json.loads(line)) else "invalid"
    print(f"out.jsonl:{i} {digest} {verdict}")

# The capabilities line (ui.md §5.4) carries the "1.0" structure of
# renderer_capabilities.json, with the version in the envelope. So the
# object that the schema checks is {version: body}.
caps = Draft202012Validator(json.load(open(os.path.join(spec, "renderer_capabilities.json"))), registry=reg)
for i, line in enumerate(open(os.path.join(here, "caps.jsonl")), 1):
    line = line.rstrip("\n")
    digest = hashlib.sha256(line.encode()).hexdigest()[:16]
    obj = json.loads(line)
    verdict = "valid" if set(obj) == {"version", "rendererCapabilities"} and caps.is_valid({obj["version"]: obj["rendererCapabilities"]}) else "invalid"
    print(f"caps.jsonl:{i} {digest} {verdict}")
