package a2ui

// The spike's bounds. Every count and length from the wire is checked
// against one of these before it becomes an int or an allocation
// (AGENTS.md, "Tests"). The numbers are the spike's own choice [D].
const (
	MaxString     = 4096
	MaxPath       = 256
	MaxID         = 64
	MaxItems      = 1024
	MaxDepth      = 16
	MaxComponents = 512
	MaxProps      = 16
	// MaxBatch is the most messages in one batch. A diff (Messages) makes
	// at most 2+maxDataMsgs+1 for each of MaxSurfaces surfaces, under it.
	MaxBatch    = 2048
	MaxSurfaces = 64
)

// CatalogID names mosey's catalog. A2UI v1.0 asks for an id under a
// domain the author owns (createSurface.catalogId).
const CatalogID = "github.com/danielbodart/mosey/catalog/v1"

// PropKind is what a property holds. A2UI's catalogs say this with JSON
// Schema $refs (DynamicString, Child, ChildList, Action ...); mosey's
// catalog is a Go table, and catalog.json is made from it.
type PropKind uint8

const (
	KString   PropKind = iota + 1 // DynamicString
	KNumber                       // DynamicNumber
	KBool                         // DynamicBoolean
	KEnum                         // a literal string from a fixed list
	KChild                        // a component id (A2UI "Child")
	KChildren                     // A2UI "ChildList": ids, or a template
	KAction                       // A2UI "Action": an event or a local call
)

// PropDef is one property of a component.
type PropDef struct {
	Name string
	Kind PropKind
	Enum []string
	Doc  string
}

// CompDef is one component of the catalog. Code is its number on the
// binary wire, in place of the name.
type CompDef struct {
	Name  string
	Code  uint64
	Props []PropDef
	Doc   string
	// Native is true for the components whose content moseygui draws
	// itself and no document can reach into: the terminal and a slot.
	Native bool
}

var weight = PropDef{"weight", KNumber, nil, "Flex weight inside a Row or Column, as A2UI's basic catalog has it."}

var justify = PropDef{"justify", KEnum, []string{"start", "center", "end", "spaceBetween"}, "Main-axis arrangement."}

// Catalog is mosey's catalog for spike S13. Column, Row, Text and Button
// follow A2UI's basic catalog; the rest are mosey's.
var Catalog = []CompDef{
	{Name: "Column", Code: 1, Doc: "Children top to bottom.", Props: []PropDef{
		{"children", KChildren, nil, "Ids, or a template over a data-model list."}, justify, weight}},
	{Name: "Row", Code: 2, Doc: "Children left to right.", Props: []PropDef{
		{"children", KChildren, nil, "Ids, or a template over a data-model list."}, justify, weight}},
	{Name: "Text", Code: 3, Doc: "Plain text. No Markdown, no links.", Props: []PropDef{
		{"text", KString, nil, "The text."},
		{"variant", KEnum, []string{"body", "caption", "title"}, "Style."}, weight}},
	{Name: "Button", Code: 4, Doc: "A button with one child as its label.", Props: []PropDef{
		{"child", KChild, nil, "The label."},
		{"action", KAction, nil, "What a press does."},
		{"variant", KEnum, []string{"default", "primary", "borderless"}, "Style."}, weight}},
	{Name: "Terminal", Code: 5, Native: true, Doc: "A slot that moseygui fills with the terminal of one session. Its cells, keys, IME, selection and size are moseygui's, never the document's.", Props: []PropDef{
		{"session", KString, nil, "The session id."}, weight}},
	{Name: "TabStrip", Code: 6, Doc: "A row of tabs, one per child. A press writes the item's key to selected (two-way, as A2UI's input components).", Props: []PropDef{
		{"children", KChildren, nil, "Usually a template over /sessions."},
		{"selected", KString, nil, "Bound path that holds the selected key."},
		{"key", KString, nil, "Relative path of an item's key (default \"id\")."}, weight}},
	{Name: "SessionList", Code: 7, Doc: "A vertical list of sessions, one per child, with the same selection as TabStrip.", Props: []PropDef{
		{"children", KChildren, nil, "Usually a template over /sessions."},
		{"selected", KString, nil, "Bound path that holds the selected key."},
		{"key", KString, nil, "Relative path of an item's key (default \"id\")."}, weight}},
	{Name: "StatusMark", Code: 8, Doc: "A program's status (OSC 7501) as a dot. Not a trust mark: D9's root, container and host marks are in the native frame.", Props: []PropDef{
		{"status", KString, nil, "idle, working, blocked or done; usually bound."}, weight}},
	{Name: "Progress", Code: 9, Doc: "A bar from 0 to 1.", Props: []PropDef{
		{"value", KNumber, nil, "0 to 1."}, weight}},
	{Name: "Panel", Code: 10, Native: true, Doc: "A slot for panels from programs. A far-side surface asks for a slot by name in createSurface.metadata.extensions.mosey_slot; it shows only if the layout has that slot (G18 layer 3).", Props: []PropDef{
		{"slot", KEnum, []string{"side", "bottom"}, "The slot's name."}, weight}},
}

// Functions are the catalog's functions, by wire code. Only formatString:
// a bounded interpolation, not a language (G18: "bounded expressions
// only").
var Functions = []string{"", "formatString"}

var byName = map[string]*CompDef{}
var byCode = map[uint64]*CompDef{}

func init() {
	for i := range Catalog {
		c := &Catalog[i]
		byName[c.Name] = c
		byCode[c.Code] = c
	}
}

// Lookup finds a component by name.
func Lookup(name string) (*CompDef, bool) { c, ok := byName[name]; return c, ok }

// LookupCode finds a component by wire code.
func LookupCode(code uint64) (*CompDef, bool) { c, ok := byCode[code]; return c, ok }

// Prop finds a property of c by name, with its index (the wire code).
func (c *CompDef) Prop(name string) (int, *PropDef) {
	for i := range c.Props {
		if c.Props[i].Name == name {
			return i, &c.Props[i]
		}
	}
	return -1, nil
}

// FuncCode is the wire code of a function, or 0.
func FuncCode(name string) uint64 {
	for i, f := range Functions {
		if i > 0 && f == name {
			return uint64(i)
		}
	}
	return 0
}
