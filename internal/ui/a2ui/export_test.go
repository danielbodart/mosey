package a2ui

// WithUnchecked is s with x, and none of With's checks. Only the external
// burst test uses it, to send a surface over MaxSurface when it looks for
// the largest surface that goes in one burst (ui.md §4.3).
func (s *Surfaces) WithUnchecked(x *Surface) *Surfaces {
	n := s.Clone()
	if n.m == nil {
		n.m = map[uint64]*Surface{}
	}
	n.m[x.Seq] = x
	return n
}

// probe is a component of the tests only. It has a property of each kind
// that no component of catalog v1 has yet (docs/plans/base-catalog-and-
// themes.md §3.2), so the JSON checks, the wire and the fuzz targets
// cover those kinds before stage 3 gives them their components. It is
// not in Catalog, so catalog.json and the codes of ui.md §7 do not
// change: only LookupComponent and LookupCode find it, in this package's
// tests.
var probe = ComponentDef{Name: "Probe", Code: 200, Props: []PropDef{
	{Name: "tabs", Index: 1, Kind: KTabs, Critical: true},
	{Name: "count", Index: 2, Kind: KLitNumber},
	{Name: "on", Index: 3, Kind: KLitBool},
	{Name: "chosen", Index: 4, Kind: KStringList},
	{Name: "options", Index: 5, Kind: KOptions},
	{Name: "label", Index: 6, Kind: KString},
	{Name: "@checks", Index: 7, Kind: KChecks},
}}

func init() {
	byName[probe.Name] = &probe
	byCode[probe.Code] = &probe
}
