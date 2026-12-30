package a2ui

import (
	"encoding/json"
	"fmt"

	"github.com/danielbodart/mosey/internal/ui/tlv"
	"github.com/danielbodart/mosey/internal/uisock"
)

// The bounds of one surface (ui.md §15). Each count and length from a
// socket line or the wire is held to one of these, or to the bounds of a
// value in ui/tlv (MaxString, MaxItems, MaxDepth), before it becomes an
// int or an allocation (AGENTS.md, "Tests"). The value's bounds are
// ui/tlv's alone, because it reads the values from the wire and imports
// nothing (ui.md §4.2); tlv.MaxDepth also bounds the levels of a
// surface's component tree, root included (ui.md §5.3 step 3). Each is a
// [choice] that is open to discussion: a check that hits one refuses the
// input, and nothing works around it (ui.md §15).
const (
	// MaxID bounds a surface id or a component id, and an action's name
	// [choice: S13].
	MaxID = 64
	// MaxPath bounds a binding path or an updateDataModel path, in its
	// RFC 6901 text form [choice: S13].
	MaxPath = 256
	// MaxComponents bounds the components of one surface [choice: S13].
	MaxComponents = 512
	// MaxGroup bounds mosey_group, and the group of a Surfaces component
	// [choice] (ui.md §11).
	MaxGroup = 32
	// MaxKeys bounds the members of mosey_keys [choice] (ui.md §12).
	MaxKeys = 16
	// MaxSurfaces bounds the surfaces of one session [choice: S13].
	MaxSurfaces = 64
	// MaxFieldText bounds the text that the renderer lets the user type
	// into one TextField (ui.md §7) [choice: far longer than a passphrase
	// that a person types]. A press carries the value in its context and,
	// with sendDataModel, in its edits too, so two of them and the rest
	// of an action event stay under MaxKeyEvent.
	MaxFieldText = 1024
	// MaxOptions bounds the options of one KOptions property: a
	// ChoicePicker's options or a FileChooser's entries [choice: under
	// tlv.MaxItems] (docs/plans/base-catalog-and-themes.md §7).
	MaxOptions = 256
	// MaxTabs bounds the tabs of one KTabs property [choice] (§7 of the
	// same plan).
	MaxTabs = 32
	// MaxSurface bounds one surface's create record body, so that one
	// surface fits in one SSP burst [G20 (3)] (ui.md §4.3): a surface of
	// this size went in 14 fragments of 16 [M]. Surface.Size gives the
	// length that proto holds a message to (ui.md §5.3 step 5).
	MaxSurface = 16_384
)

// CatalogID names catalog v1 in A2UI JSON (ui.md §7). A2UI asks for an id
// under a name that the author owns (agent_to_renderer.json, catalogId).
const CatalogID = "https://github.com/danielbodart/mosey/catalog/v1"

// BasicCatalogID names A2UI v1.0's basic catalog [A2UI
// catalogs/basic/v1/catalog.json, catalogId]. mosey's catalog restates
// the basic components and functions, so one implementation serves both
// ids (B25 of docs/plans/base-catalog-and-themes.md, ui.md §7).
const BasicCatalogID = "https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"

// SupportedCatalogIDs are the catalog ids that moseygui takes, mosey's
// first (§3.7 rule 6 of the same plan). catalog.json names them.
var SupportedCatalogIDs = []string{CatalogID, BasicCatalogID}

// CatalogRef is the catalog that a surface, a component or a call names
// in A2UI JSON (§3.7 of the same plan). It is not on the wire: the codes
// of the components and the functions are unique across both catalogs,
// so the TLV carries the codes only, and no protocol number changes.
type CatalogRef uint8

const (
	// NoCatalog is no catalog id: a surface with no default, or an item
	// that takes the surface's default.
	NoCatalog CatalogRef = iota
	// MoseyCatalog is CatalogID.
	MoseyCatalog
	// BasicCatalog is BasicCatalogID.
	BasicCatalog
)

// lookupCatalog is the catalog that id names. Any other id is refused
// (§3.7 rule 5): there is no fallback [A2UI a2ui_protocol.md, catalog
// resolution].
func lookupCatalog(id string) (CatalogRef, bool) {
	switch id {
	case CatalogID:
		return MoseyCatalog, true
	case BasicCatalogID:
		return BasicCatalog, true
	}
	return NoCatalog, false
}

func (c CatalogRef) id() string {
	switch c {
	case MoseyCatalog:
		return CatalogID
	case BasicCatalog:
		return BasicCatalogID
	}
	return ""
}

// heldBack are the components of A2UI's basic catalog that mosey does not
// have yet (B1, B26). Each is refused under either id with this reason,
// so an owner learns why, not only that the name is unknown.
var heldBack = map[string]string{
	"Video":       "Video is not supported yet",
	"AudioPlayer": "AudioPlayer is not supported yet",
}

// CatalogV1 is catalog v1's number in the TLV (ui.md §4.2, §7).
const CatalogV1 = 1

// PropKind is what a property holds. A2UI's catalogs say this with JSON
// Schema references (DynamicString, Child, ChildList, Action); mosey's
// catalog is a Go table, and catalog.json is made from it (ui.md §7).
type PropKind uint8

const (
	// KString is A2UI's DynamicString: a literal string or a binding.
	KString PropKind = iota + 1
	// KNumber is A2UI's DynamicNumber: a literal number or a binding.
	KNumber
	// KBool is A2UI's DynamicBoolean: a literal boolean or a binding.
	KBool
	// KEnum is a literal string from a fixed list.
	KEnum
	// KChild is A2UI's Child: one component id.
	KChild
	// KChildren is A2UI's ChildList: ids, or a template over a list in the
	// data model.
	KChildren
	// KAction is A2UI's Action: an event for the owner, or a call that
	// the client runs at the press (Action).
	KAction
	// KGroup is a literal group name, or "" for the default place (ui.md
	// §11).
	KGroup
	// KLitNumber is a literal number, with no binding: a value that the
	// renderer needs to lay a component out, such as a Slider's min
	// (docs/plans/base-catalog-and-themes.md §3.2).
	KLitNumber
	// KLitBool is a literal boolean, with no binding, such as a
	// ChoicePicker's filterable.
	KLitBool
	// KStringList is A2UI's DynamicStringList: a literal list of strings,
	// at most tlv.MaxItems, or a binding.
	KStringList
	// KOptions is a list of at most MaxOptions options, each a label (a
	// DynamicString) and a literal value [A2UI ChoicePicker.options].
	KOptions
	// KTabs is a list of 1 to MaxTabs tabs, each a title (a
	// DynamicString) and a child id [A2UI Tabs.tabs].
	KTabs
	// KChecks is A2UI's @checks: at most MaxChecks checks, each a
	// condition, a binding or a call that gives a boolean, and an
	// optional message [A2UI common_types.json, CheckRule].
	KChecks
	// KIcon is A2UI's Icon.name: a name of the PropDef's Enum, an object
	// {svgPath} whose value is a DynamicString, or a binding to a name
	// [A2UI Icon.name]. Prop.Dyn holds the name, the binding or the
	// svgPath; Prop.Text is "svgPath" for the object form, the member
	// that the object has, and "" for the others.
	KIcon
	// KImage is an Image's url: a literal data: URL of a PNG or a JPEG
	// picture only, and no binding or call (B2 and §3.5 of
	// docs/plans/base-catalog-and-themes.md). Prop.Image holds the
	// picture.
	KImage
	// KAccess is A2UI's @accessibility, which every component may have
	// [A2UI common_types.json, ComponentCommon, AccessibilityAttributes]:
	// a label and a description, each a DynamicString, live, one of
	// AccessLive, and hidden, a DynamicBoolean. Prop.Access holds them
	// [D: Dan, 2026-12-30, B36 of docs/plans/base-catalog-and-themes.md].
	KAccess
)

// AccessIndex is the TLV index of @accessibility on every component. It
// is past the index of every property of catalog v1, and the same on
// each component, so that a property that a later release adds to a
// component keeps its place in index order (ui.md §4.2).
const AccessIndex = 64

// UserMessageIndex is the TLV index of the userMessage of a component's
// action, on every component that has an action. It is an optional
// record of its own and not a part of the action prop, so that a client
// from before B36 skips it as an unknown optional prop and keeps the
// action, as ui.md §4.2 asks of an addition ("an older client does not
// refuse a newer server's diff"). No property has this index.
const UserMessageIndex = 65

// AccessLive are the values of @accessibility's live, A2UI's default
// first [A2UI common_types.json, AccessibilityAttributes.live].
var AccessLive = []string{"off", "polite", "assertive"}

// docAccess is the description of @accessibility.
const docAccess = "Attributes for assistive technologies, such as a screen reader: label, a short name that replaces " +
	"the name that the renderer derives from what the component shows; description, more about it; " +
	"live, off, polite or assertive, how a screen reader reads a change; and hidden, true to hide the component and its children from them."

// PropDef is one property of a component.
type PropDef struct {
	Name string
	// Index is the property's number in the TLV (ui.md §4.2). The indexes
	// go up in table order, and every critical property comes before
	// every optional one, so each section's indexes are strictly
	// increasing.
	Index uint8
	Kind  PropKind
	// Critical says that a renderer that does not know the property must
	// refuse the component (ui.md §4.2, versioning.md §8). A critical
	// property is also required: each one carries what the component is
	// for, so a component without it is refused.
	Critical bool
	// Enum is the list of a KEnum; the first value is the default, which
	// an unknown value from the wire reads as (versioning.md §8.2 rule 5).
	Enum []string
	// Whole marks a KLitNumber that is a whole number of at least 1, as
	// A2UI's Slider.steps is ("type": "integer", "minimum": 1).
	Whole bool
	// DateTime marks a KString whose literal must be an ISO 8601 date,
	// time or date-time (datetime.Parse), as A2UI's schema gives
	// DateTimeInput.min and max the formats date, time and date-time. A
	// binding or a call is the data model's, which the renderer reads.
	DateTime bool
	// Colour marks a KString whose literal must be a colour "#rrggbb"
	// (IsColour), as a ColorPicker's value is. A binding or a call is
	// the data model's, which the renderer reads.
	Colour bool
	// DirPath marks a KString whose literal must be a directory's path
	// (IsDirPath), as a FileChooser's directory is. FilePaths marks a
	// KOptions whose values, or a KStringList whose literal's strings,
	// must be paths (IsFilePath), as a FileChooser's entries and value
	// are (files.go). A binding or a call is the data model's, which the
	// renderer reads.
	DirPath, FilePaths bool
	Doc                string
}

// ComponentDef is one component of the catalog.
type ComponentDef struct {
	Name string
	// Code is the component's number in the TLV (ui.md §7).
	Code uint8
	// LocalOnly marks Terminal and Surfaces: only the local layout may
	// hold them. proto refuses them from the socket, and the client in
	// every catalog 1 surface from the wire, so no document from the far side can
	// shape, hide or hold a frame, or show the terminal [G20 (1)] (ui.md
	// §4.4, §7).
	LocalOnly bool
	// Mosey marks a component of mosey's catalog that is not in A2UI's
	// basic catalog. It is refused under the basic id (§3.7 rule 4 of
	// docs/plans/base-catalog-and-themes.md).
	Mosey bool
	Props []PropDef
	Doc   string
}

// The texts that catalog.json gives agents about stale actions and size
// (ui.md §10). They are in the catalog's own descriptions, because that is
// what an agent reads.
const (
	docAction = "What a press does: an event to the surface's owner, or a functionCall that the client runs, " +
		"such as {\"functionCall\": {\"@call\": \"openUrl\", \"args\": {\"url\": \"https://example.com/\"}}}, which sends no event. " +
		"openUrl opens an http or https URL as a click on a terminal link does. " +
		"In an event, bind the subject's id into the context, for example {\"plan\": {\"@path\": \"id\"}}, " +
		"so that a press on an old view still names the subject that the user saw. " +
		"In a list, bind the row's value, never its position."
	docListChildren = "Ids, or a template {componentId, path} over a list in the data model. " +
		"A template binds each row's value, never its position. " +
		"Page large data: send the rows that show, and change them when the user scrolls."
	docChildren = "Ids, or a template {componentId, path} over a list in the data model."
	docWeight   = "Flex weight inside a Row or a Column."
	docJustify  = "Main-axis arrangement."
	docAlign    = "Cross-axis alignment of the children. stretch, the default, makes each child as wide " +
		"across as the container; start, center and end keep each child's own size."
)

// Catalog is catalog v1 (ui.md §7). It becomes the full A2UI v1.0
// basic catalog, with mosey's own components, in the stages of
// docs/plans/base-catalog-and-themes.md (B1). Column, Row, Text and Button follow
// A2UI's basic catalog; List takes the hosts and the sessions lists of
// stage one (ui.md §7.1); Terminal and Surfaces are for the local layout
// only. TextField is A2UI's basic catalog's TextField, with the variants
// shortText and obscured, inside catalog v1 [D: Dan, 2026-12-20],
// longText, whose value has its own bound, tlv.MaxLongText [D: Dan,
// 2026-12-27] (longtext.go), and number, a one-line field whose value is
// still a string, as A2UI's DynamicString value says (stage 3 step 11
// of docs/plans/base-catalog-and-themes.md).
var Catalog = []ComponentDef{
	{Name: "Column", Code: 1, Doc: "Children from top to bottom.", Props: []PropDef{
		{Name: "children", Index: 1, Kind: KChildren, Critical: true, Doc: docChildren},
		{Name: "justify", Index: 2, Kind: KEnum, Enum: justify, Doc: docJustify},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight},
		{Name: "align", Index: 4, Kind: KEnum, Enum: align, Doc: docAlign}}},
	{Name: "Row", Code: 2, Doc: "Children from left to right.", Props: []PropDef{
		{Name: "children", Index: 1, Kind: KChildren, Critical: true, Doc: docChildren},
		{Name: "justify", Index: 2, Kind: KEnum, Enum: justify, Doc: docJustify},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight},
		{Name: "align", Index: 4, Kind: KEnum, Enum: align, Doc: docAlign}}},
	{Name: "Text", Code: 3, Doc: "Text, with a fixed Markdown subset: **bold**, *italic* and `inline code`. " +
		"There are no links, images, HTML, headings or lists: their syntax shows as it is written. Use a Button for a link.", Props: []PropDef{
		{Name: "text", Index: 1, Kind: KString, Critical: true, Doc: "The text, in the Markdown subset. A backslash before a mark shows the mark."},
		{Name: "variant", Index: 2, Kind: KEnum, Enum: []string{"body", "caption", "title", "chip"}, Doc: "The style."},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight}}},
	{Name: "Button", Code: 4, Doc: "A button with one child as its label.", Props: []PropDef{
		{Name: "child", Index: 1, Kind: KChild, Critical: true, Doc: "The label."},
		{Name: "action", Index: 2, Kind: KAction, Critical: true, Doc: docAction},
		{Name: "variant", Index: 3, Kind: KEnum, Enum: []string{"default", "primary", "borderless"}, Doc: "The style."},
		{Name: "weight", Index: 4, Kind: KNumber, Doc: docWeight},
		// A2UI's Checkable: a Button whose checks fail is disabled
		// [A2UI catalogs/basic/v1/catalog.json, Button; web_core's
		// Button] (step 16 of §8.4 of
		// docs/plans/base-catalog-and-themes.md).
		{Name: "@checks", Index: 5, Kind: KChecks, Doc: "Checks that must pass for the button to take a press: " +
			"each a condition, a binding or a call that gives a boolean, and an optional message. A button whose checks fail is disabled."}}},
	{Name: "List", Code: 5, Doc: "A list that scrolls.", Props: []PropDef{
		{Name: "children", Index: 1, Kind: KChildren, Critical: true, Doc: docListChildren},
		{Name: "weight", Index: 2, Kind: KNumber, Doc: docWeight},
		{Name: "direction", Index: 3, Kind: KEnum, Enum: []string{"vertical", "horizontal"},
			Doc: "The direction in which the rows go and the list scrolls."},
		{Name: "align", Index: 4, Kind: KEnum, Enum: align, Doc: docAlign}}},
	{Name: "Terminal", Code: 6, LocalOnly: true, Mosey: true, Doc: "The local layout only: the terminal of the session's connection. " +
		"Its cells, keys, selection and size are moseygui's, never a document's.", Props: []PropDef{
		{Name: "weight", Index: 1, Kind: KNumber, Doc: docWeight}}},
	{Name: "Surfaces", Code: 7, LocalOnly: true, Mosey: true, Doc: "The local layout only: a place that shows the surfaces of one group, " +
		"each in its frame, in the order that they were created.", Props: []PropDef{
		{Name: "group", Index: 1, Kind: KGroup, Critical: true, Doc: "The group that this place shows; \"\" is the default place."},
		{Name: "frame", Index: 2, Kind: KEnum, Enum: []string{"bar", "line"}, Doc: "The shape of the frames: two lines, or one."},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight}}},
	{Name: "TextField", Code: 8, Doc: "A field for text input. As the user types, the renderer writes the text " +
		"to its own copy of the data model at the path that value binds (A2UI's two-way binding). " +
		"A Button's action context binds that path to send the text; with sendDataModel, the data model carries it too. " +
		"Enter in the field does nothing by itself: bind Enter in mosey_keys to submit.", Props: []PropDef{
		{Name: "label", Index: 1, Kind: KString, Critical: true, Doc: "The text label for the input field."},
		{Name: "value", Index: 2, Kind: KString, Critical: true, Doc: "The value of the text field: bind it to a path, such as {\"@path\": \"/name\"}."},
		{Name: "variant", Index: 3, Kind: KEnum, Enum: []string{"shortText", "obscured", "longText", "number"},
			Doc: "shortText: one line. obscured: one line that shows a dot for each character, for a password; copy and cut do nothing. " +
				"longText: text of up to 8192 bytes, where every other string is at most 4096; " +
				"send the field before a long value at its path, and take the long value away before the field. " +
				"number: one line that takes only the characters of a number; the renderer writes the text, a string, " +
				"only while it is a number, such as -12.5 or 1e3, or empty."},
		{Name: "weight", Index: 4, Kind: KNumber, Doc: docWeight},
		// A2UI's Checkable, which replaces v0.8's validationRegexp
		// [A2UI v1.0 evolution guide] (step 16 of §8.4 of
		// docs/plans/base-catalog-and-themes.md).
		{Name: "@checks", Index: 5, Kind: KChecks, Doc: docChecks},
		// A2UI's placeholder: the text in the empty field, in the
		// theme's control.field.placeholder [D: Dan, 2026-12-30, B36 of
		// docs/plans/base-catalog-and-themes.md].
		{Name: "placeholder", Index: 6, Kind: KString,
			Doc: "The text to display in the empty field. With a placeholder, the label shows above the field."}}},
	// Image is A2UI's basic catalog's, with the code of §3.1 of
	// docs/plans/base-catalog-and-themes.md. Its url is a data: URL only
	// (B2). fit and variant start with A2UI's defaults, fill and
	// mediumFeature, because an absent value reads as the first one
	// (§3.1 of the same plan).
	{Name: "Image", Code: 9, Doc: "A picture.", Props: []PropDef{
		{Name: "url", Index: 1, Kind: KImage, Critical: true,
			Doc: "The picture, as a literal data: URL of a PNG or a JPEG in base64, such as \"data:image/png;base64,...\". " +
				"No other URL, binding or call is taken: mosey fetches nothing. A picture is at most 49152 bytes and 1048576 pixels, " +
				"and a surface has at most 4 pictures of 65536 bytes together."},
		{Name: "description", Index: 2, Kind: KString, Doc: "Accessibility text for the image."},
		{Name: "fit", Index: 3, Kind: KEnum, Enum: []string{"fill", "contain", "cover", "none", "scaleDown"},
			Doc: "How the picture fits its box, as CSS's object-fit."},
		{Name: "variant", Index: 4, Kind: KEnum, Enum: []string{"mediumFeature", "icon", "avatar", "smallFeature", "largeFeature", "header"},
			Doc: "The size and the style of the box."},
		{Name: "weight", Index: 5, Kind: KNumber, Doc: docWeight}}},
	// Icon is A2UI's basic catalog's, with the code of §3.1 of
	// docs/plans/base-catalog-and-themes.md. internal/gui/icons draws each
	// name (B11).
	{Name: "Icon", Code: 10, Doc: "An icon, in the colour of the text round it.", Props: []PropDef{
		{Name: "name", Index: 1, Kind: KIcon, Critical: true, Enum: IconNames,
			Doc: "The icon: one of the names; {\"svgPath\": path} with SVG path data in a 24 by 24 box, " +
				"at most 2048 bytes and 512 segments; or a binding to a name. A bound value that is not a name or a path draws nothing."},
		{Name: "weight", Index: 2, Kind: KNumber, Doc: docWeight}}},
	// Card and Divider are A2UI's basic catalog's [A2UI
	// catalogs/basic/v1/catalog.json], with the codes of §3.1 of
	// docs/plans/base-catalog-and-themes.md.
	{Name: "Card", Code: 11, Doc: "A container for one child, on a fill of its own.", Props: []PropDef{
		{Name: "child", Index: 1, Kind: KChild, Critical: true,
			Doc: "The content: one component. To show more, put them in a Row or a Column and name that."},
		{Name: "weight", Index: 2, Kind: KNumber, Doc: docWeight}}},
	// Tabs is A2UI's basic catalog's [A2UI catalogs/basic/v1/catalog.json],
	// with the code of §3.1 of docs/plans/base-catalog-and-themes.md. It
	// is a normal content component (B7). A2UI makes tabs required, so it
	// is critical. Each tab's child is a child of the Tabs in the strict
	// tree (childIDs). Which tab is active is the renderer's own state,
	// as A2UI's guide says ("Maintain a local selectedIndex state"): it
	// goes to no one.
	{Name: "Tabs", Code: 12, Doc: "A set of tabs, each with a title and a child component. " +
		"Only the active tab's child shows; the first tab is active at the start. " +
		"Which tab is active is the renderer's own state.", Props: []PropDef{
		{Name: "tabs", Index: 1, Kind: KTabs, Critical: true,
			Doc: "The tabs, 1 to 32: each a title and the id of its child component."},
		{Name: "weight", Index: 2, Kind: KNumber, Doc: docWeight}}},
	// Modal is A2UI's basic catalog's [A2UI catalogs/basic/v1/catalog.json],
	// with the code of §3.1 of docs/plans/base-catalog-and-themes.md. A2UI
	// makes trigger and content required, so both are critical; each is a
	// child of the Modal in the strict tree (childIDs). Whether it is open
	// is the renderer's own state, as in A2UI's renderers (an "isOpen"
	// state, false at the start): it goes to no one. It draws inside its
	// own surface's panel, within its frame (B6).
	{Name: "Modal", Code: 13, Doc: "A dialog: only its trigger shows, and an interaction with the trigger opens the dialog over the surface, " +
		"with the content in it. Esc, the close button or a click outside the dialog closes it. " +
		"Whether it is open is the renderer's own state.", Props: []PropDef{
		{Name: "trigger", Index: 1, Kind: KChild, Critical: true,
			Doc: "The id of the component that opens the dialog when the user interacts with it, such as a Button."},
		{Name: "content", Index: 2, Kind: KChild, Critical: true,
			Doc: "The id of the component that shows in the dialog."},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight}}},
	{Name: "Divider", Code: 14, Doc: "A line that divides components.", Props: []PropDef{
		{Name: "axis", Index: 1, Kind: KEnum, Enum: []string{"horizontal", "vertical"}, Doc: "The direction of the line."},
		{Name: "weight", Index: 2, Kind: KNumber, Doc: docWeight}}},
	// CheckBox is A2UI's basic catalog's [A2UI
	// catalogs/basic/v1/catalog.json], with the code of §3.1 of
	// docs/plans/base-catalog-and-themes.md. A2UI makes label and value
	// required, so they are critical here. @checks is A2UI's Checkable,
	// which internal/gui/checks evaluates.
	{Name: "CheckBox", Code: 15, Doc: "A box that the user checks or clears, with a label. " +
		"As the user changes it, the renderer writes true or false to its own copy of the data model " +
		"at the path that value binds (A2UI's two-way binding), as a TextField writes its text.", Props: []PropDef{
		{Name: "label", Index: 1, Kind: KString, Critical: true, Doc: "The text to display next to the checkbox."},
		{Name: "value", Index: 2, Kind: KBool, Critical: true,
			Doc: "The state: true for checked. Bind it to a path, such as {\"@path\": \"/agree\"}, so that the user can change it."},
		{Name: "@checks", Index: 3, Kind: KChecks, Doc: docChecks},
		{Name: "weight", Index: 4, Kind: KNumber, Doc: docWeight}}},
	// Slider is A2UI's basic catalog's, with the code of §3.1 of
	// docs/plans/base-catalog-and-themes.md. A2UI makes value and max
	// required, so they are critical here; min and max are literal
	// numbers and steps a literal whole number of at least 1, as A2UI's
	// schema says, so the renderer lays the track out from the surface
	// alone.
	{Name: "Slider", Code: 17, Doc: "A control for a number within a range. " +
		"As the user moves it, the renderer writes the number to its own copy of the data model " +
		"at the path that value binds (A2UI's two-way binding), as a TextField writes its text. " +
		"It writes only a number from min to max, on a step when steps is set.", Props: []PropDef{
		{Name: "value", Index: 1, Kind: KNumber, Critical: true,
			Doc: "The current value. Bind it to a path, such as {\"@path\": \"/volume\"}, so that the user can change it."},
		{Name: "max", Index: 2, Kind: KLitNumber, Critical: true, Doc: "The maximum value of the slider."},
		{Name: "label", Index: 3, Kind: KString, Doc: "The label for the slider."},
		{Name: "min", Index: 4, Kind: KLitNumber, Doc: "The minimum value of the slider: 0 when it is absent."},
		{Name: "steps", Index: 5, Kind: KLitNumber, Whole: true,
			Doc: "The number of discrete divisions in the slider range. If specified, the slider will snap to discrete values."},
		{Name: "@checks", Index: 6, Kind: KChecks, Doc: docChecks},
		{Name: "weight", Index: 7, Kind: KNumber, Doc: docWeight}}},
	// ChoicePicker is A2UI's basic catalog's, with the code of §3.1 of
	// docs/plans/base-catalog-and-themes.md. A2UI makes options and
	// value required, so they are critical here. Each enum starts with
	// A2UI's default, as a value that a receiver does not know reads as
	// the first (versioning.md §8.2 rule 5): mutuallyExclusive and
	// checkbox. displayStyle chooses the look, as A2UI says; the theme
	// only styles each look (§4.1 of the plan).
	{Name: "ChoicePicker", Code: 16, Doc: "A component for choosing one or more options from a list. " +
		"As the user chooses, the renderer writes the values of the chosen options to its own copy of the data model " +
		"at the path that value binds (A2UI's two-way binding), as a TextField writes its text. " +
		"It writes only values of its options, each once.", Props: []PropDef{
		{Name: "options", Index: 1, Kind: KOptions, Critical: true,
			Doc: "The options: each a label to show and the value that the renderer writes when the user chooses it."},
		{Name: "value", Index: 2, Kind: KStringList, Critical: true,
			Doc: "The values of the chosen options. Bind it to a path, such as {\"@path\": \"/colours\"}, so that the user can change it."},
		{Name: "label", Index: 3, Kind: KString, Doc: "The label for the group of options."},
		{Name: "variant", Index: 4, Kind: KEnum, Enum: []string{"mutuallyExclusive", "multipleSelection"},
			Doc: "mutuallyExclusive: the user chooses one option. multipleSelection: the user chooses any number."},
		{Name: "displayStyle", Index: 5, Kind: KEnum, Enum: []string{"checkbox", "chips"},
			Doc: "checkbox: a list of check boxes, or of radio buttons when the choice is mutually exclusive. chips: a row of chips that wraps."},
		{Name: "filterable", Index: 6, Kind: KLitBool,
			Doc: "If true, a filter field shows above the options; it shows only the options whose label holds its text."},
		{Name: "@checks", Index: 7, Kind: KChecks, Doc: docChecks},
		{Name: "weight", Index: 8, Kind: KNumber, Doc: docWeight}}},
	// DateTimeInput is A2UI's basic catalog's, with the code of §3.1 of
	// docs/plans/base-catalog-and-themes.md. A2UI makes value required,
	// so it is critical here. enableDate and enableTime are literal
	// booleans, as A2UI's schema says, and min and max are dynamic
	// strings whose literal is an ISO 8601 date, time or date-time
	// (internal/ui/datetime). value is a DynamicString with no format:
	// a value that the renderer cannot read shows as it is.
	{Name: "DateTimeInput", Code: 18, Doc: "An input for a date, a time, or both. " +
		"As the user enters it, the renderer writes it to its own copy of the data model " +
		"at the path that value binds (A2UI's two-way binding), as a TextField writes its text: " +
		"YYYY-MM-DD for a date, HH:MM for a time, and YYYY-MM-DDTHH:MM for both. " +
		"When the value before had seconds or a zone, such as 2026-10-12T10:00:00Z, the renderer keeps them as they are. " +
		"It writes only a whole value from min to max, or an empty string when the user clears it.", Props: []PropDef{
		{Name: "value", Index: 1, Kind: KString, Critical: true,
			Doc: "The selected date and/or time value in ISO 8601 format. If not yet set, initialize with an empty string. " +
				"Bind it to a path, such as {\"@path\": \"/when\"}, so that the user can change it."},
		{Name: "label", Index: 2, Kind: KString, Doc: "The text label for the input field."},
		{Name: "enableDate", Index: 3, Kind: KLitBool,
			Doc: "If true, allows the user to select a date. With neither enableDate nor enableTime, the input is for a date."},
		{Name: "enableTime", Index: 4, Kind: KLitBool, Doc: "If true, allows the user to select a time."},
		{Name: "min", Index: 5, Kind: KString, DateTime: true, Doc: "The minimum allowed date/time in ISO 8601 format."},
		{Name: "max", Index: 6, Kind: KString, DateTime: true, Doc: "The maximum allowed date/time in ISO 8601 format."},
		{Name: "@checks", Index: 7, Kind: KChecks, Doc: docChecks},
		{Name: "weight", Index: 8, Kind: KNumber, Doc: docWeight}}},
	// ColorPicker is mosey's own (B3), with the code and the properties
	// of §3.1 of docs/plans/base-catalog-and-themes.md: value is
	// critical, label optional. value is a DynamicString whose literal
	// is "#rrggbb"; a bound value that is not one shows with the error
	// edge, and the renderer writes nothing until the user makes a
	// colour. It is an input: the write counts cover its path.
	{Name: "ColorPicker", Code: 19, Mosey: true, Doc: "A control for a colour: a swatch, three sliders for the colour's " +
		"OKLCH lightness, chroma and hue, and a field for its hex. " +
		"As the user changes it, the renderer writes the colour as #rrggbb in lower case to its own copy of the data model " +
		"at the path that value binds (A2UI's two-way binding), as a TextField writes its text. " +
		"A colour that the sliders make outside sRGB loses chroma until it fits; a hex that the user types is written as typed, in lower case.", Props: []PropDef{
		{Name: "value", Index: 1, Kind: KString, Critical: true, Colour: true,
			Doc: "The colour, as #rrggbb. Bind it to a path, such as {\"@path\": \"/colour\"}, so that the user can change it. " +
				"A bound value that is not #rrggbb shows as it is, as an error."},
		{Name: "label", Index: 2, Kind: KString, Doc: "The label of the colour picker."},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight}}},
	// FileChooser is mosey's own (B3), with the code and the properties
	// of §3.1 of docs/plans/base-catalog-and-themes.md: directory,
	// entries and action are critical; value, mode and multiple are
	// optional. It shows the owner's files only (B4): the owner sends the
	// entries of each directory, and answers the event navigate with the
	// next (files.go). value is a DynamicStringList of paths, as a
	// ChoicePicker's value is a list: it is an input, so the write counts
	// cover its path. mode starts with open, the default.
	{Name: "FileChooser", Code: 21, Mosey: true, Doc: "A chooser of the owner's own files: the directory that it shows, a list of its entries, " +
		"and a button that sends action. The owner fills the list for each directory; mosey reads no file for it. " +
		"A press on a directory's entry sends the event navigate, with the context {\"path\": the entry's value}, from this component: " +
		"answer it with the directory and the entries of that path. " +
		"A press on a file's entry chooses it: the renderer writes the chosen paths, a list of strings, " +
		"to its own copy of the data model at the path that value binds (A2UI's two-way binding), as a ChoicePicker writes its values. " +
		"Bind that path in action's context to get them.", Props: []PropDef{
		{Name: "directory", Index: 1, Kind: KString, Critical: true, DirPath: true,
			Doc: "The path of the directory that the entries are in, which shows above them. A path ends with \"/\" when it is a directory's."},
		{Name: "entries", Index: 2, Kind: KOptions, Critical: true, FilePaths: true,
			Doc: "The entries of the directory, at most 256: each a label to show and its path. " +
				"A path that ends with \"/\" is a directory's, and every other path a file's. " +
				"To let the user go up, give the parent directory as an entry, such as {\"label\": \"..\", \"value\": \"/home/\"}. " +
				"A path holds no control character."},
		{Name: "action", Index: 3, Kind: KAction, Critical: true,
			Doc: "What the button under the list does: an event to the surface's owner, as a Button's action. " +
				"Bind the path of value into its context to get the chosen paths."},
		{Name: "value", Index: 4, Kind: KStringList, FilePaths: true,
			Doc: "The chosen paths. Bind it to a path, such as {\"@path\": \"/files\"}, so that the user can choose. " +
				"In mode open it holds the chosen files: one, or with multiple any number. " +
				"In mode save it holds the directory's path and the name that the user types, joined. " +
				"In mode directory it holds the directory that the user went into last; set it to the first directory."},
		{Name: "mode", Index: 5, Kind: KEnum, Enum: []string{"open", "save", "directory"},
			Doc: "open: the user chooses files that exist. save: the user types a new name, or chooses a file to replace. " +
				"directory: the user chooses a directory; only the directories show."},
		{Name: "multiple", Index: 6, Kind: KLitBool,
			Doc: "If true, in mode open the user chooses any number of files: a press on a file's entry adds it, or takes it out."},
		{Name: "weight", Index: 7, Kind: KNumber, Doc: docWeight}}},
	// ProgressBar is mosey's own (B3), with the code and the properties
	// of §3.1 of docs/plans/base-catalog-and-themes.md: it has no
	// critical property, as a bar with neither shows an empty track. Its
	// value is a DynamicNumber, so that the owner moves it with
	// updateDataModel (§6 of the same plan); the renderer holds it to 0
	// to 1. It is not an input: the user cannot change it.
	{Name: "ProgressBar", Code: 20, Mosey: true, Doc: "A bar that shows how far a task is. " +
		"The owner changes value, for example with updateDataModel at the path that it binds; the user cannot change it.", Props: []PropDef{
		{Name: "value", Index: 1, Kind: KNumber,
			Doc: "How far the task is, from 0 (nothing done) to 1 (all done). A value below 0 shows as 0, a value above 1 as 1, " +
				"and a value that is not a number, or none, as 0. An indeterminate bar does not show it."},
		{Name: "variant", Index: 2, Kind: KEnum, Enum: []string{"determinate", "indeterminate"},
			Doc: "determinate: the bar fills to value. indeterminate: a fill slides along the bar, for a task whose length is not known."},
		{Name: "weight", Index: 3, Kind: KNumber, Doc: docWeight}}},
}

// docChecks is the description of an input's @checks [A2UI
// common_types.json, Checkable].
const docChecks = "Validation checks on the input: each a condition, a binding or a call that gives a boolean, and an optional message. " +
	"The message of each check that fails shows under the input."

// justify is A2UI's main-axis arrangement of a Row and a Column [A2UI
// catalogs/basic/v1/catalog.json]. An enum value travels by its index,
// so the values that came later are appended (§3.1 of
// docs/plans/base-catalog-and-themes.md).
// IconNames are the names of an Icon, in A2UI's order [A2UI
// catalogs/basic/v1/catalog.json, Icon.name]. A name travels by its
// place in the list, so a name that comes later is appended
// (versioning.md §8.2 rule 5).
var IconNames = []string{
	"accountCircle", "add", "arrowBack", "arrowForward", "attachFile",
	"calendarToday", "call", "camera", "check", "close", "delete",
	"download", "edit", "event", "error", "fastForward", "favorite",
	"favoriteOff", "folder", "help", "home", "info", "locationOn", "lock",
	"lockOpen", "mail", "menu", "moreVert", "moreHoriz", "notificationsOff",
	"notifications", "pause", "payment", "person", "phone", "photo", "play",
	"print", "refresh", "rewind", "search", "send", "settings", "share",
	"shoppingCart", "skipNext", "skipPrevious", "star", "starHalf",
	"starOff", "stop", "upload", "visibility", "visibilityOff",
	"volumeDown", "volumeMute", "volumeOff", "volumeUp", "warning",
}

// IconSVGPath is the member of an Icon name's object form, which
// Prop.Text holds for it (KIcon).
const IconSVGPath = "svgPath"

var justify = []string{"start", "center", "end", "spaceBetween", "spaceAround", "spaceEvenly", "stretch"}

// align is A2UI's cross-axis alignment of a Row, a Column and a List,
// whose default is stretch [A2UI catalogs/basic/v1/catalog.json] (B32 of
// docs/plans/base-catalog-and-themes.md). A new enum starts with A2UI's
// default, because an absent or unknown value reads as the first one
// (§3.1 of the same plan, versioning.md §8.2 rule 5).
var align = []string{"stretch", "start", "center", "end"}

var (
	byName = map[string]*ComponentDef{}
	byCode = map[uint8]*ComponentDef{}
)

func init() {
	for i := range Catalog {
		c := &Catalog[i]
		// A2UI's ComponentCommon gives every component @accessibility
		// (KAccess, B36).
		c.Props = append(c.Props, PropDef{Name: "@accessibility", Index: AccessIndex, Kind: KAccess, Doc: docAccess})
		byName[c.Name] = c
		byCode[c.Code] = c
	}
}

// LookupComponent finds a component by its JSON name.
func LookupComponent(name string) (*ComponentDef, bool) {
	c, ok := byName[name]
	return c, ok
}

// LookupCode finds a component by its TLV code.
func LookupCode(code uint8) (*ComponentDef, bool) {
	c, ok := byCode[code]
	return c, ok
}

// Prop finds a property of c by its JSON name.
func (c *ComponentDef) Prop(name string) (*PropDef, bool) {
	for i := range c.Props {
		if c.Props[i].Name == name {
			return &c.Props[i], true
		}
	}
	return nil, false
}

// PropByIndex finds a property of c by its TLV index.
func (c *ComponentDef) PropByIndex(index uint8) (*PropDef, bool) {
	for i := range c.Props {
		if c.Props[i].Index == index {
			return &c.Props[i], true
		}
	}
	return nil, false
}

// commonTypes is where A2UI's common types are, which a schema refers to.
const commonTypes = "https://a2ui.org/specification/v1_0/common_types.json#/$defs/"

// propSchema is the JSON Schema of a property of p's kind, without its
// description.
func propSchema(p PropDef) map[string]any {
	ref := func(name string) map[string]any { return map[string]any{"$ref": commonTypes + name} }
	// pairs is a list of objects with exactly the members a, a
	// DynamicString, and b.
	pairs := func(lo, hi int, a, b string, bs map[string]any) map[string]any {
		s := map[string]any{"type": "array", "maxItems": hi, "items": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{a: ref("DynamicString"), b: bs},
			"required":             []string{a, b},
			"additionalProperties": false,
		}}
		if lo > 0 {
			s["minItems"] = lo
		}
		return s
	}
	switch p.Kind {
	case KString:
		if p.DateTime {
			// A2UI's own schema of DateTimeInput.min and max, with anyOf
			// for its oneOf: where format only annotates, as JSON Schema
			// 2020-12 has it by default, a string matches all three
			// formats, and oneOf would refuse every literal [M:
			// check.py on A2UI's schema form].
			return map[string]any{"allOf": []any{ref("DynamicString"), map[string]any{
				"if":   map[string]any{"type": "string"},
				"then": map[string]any{"anyOf": []any{map[string]any{"format": "date"}, map[string]any{"format": "time"}, map[string]any{"format": "date-time"}}},
			}}}
		}
		if p.Colour {
			return map[string]any{"allOf": []any{ref("DynamicString"), map[string]any{
				"if":   map[string]any{"type": "string"},
				"then": map[string]any{"pattern": "^#[0-9a-fA-F]{6}$"},
			}}}
		}
		if p.DirPath {
			return map[string]any{"allOf": []any{ref("DynamicString"), map[string]any{
				"if":   map[string]any{"type": "string"},
				"then": map[string]any{"pattern": dirPathPattern, "maxLength": tlv.MaxString},
			}}}
		}
		return ref("DynamicString")
	case KNumber:
		return ref("DynamicNumber")
	case KBool:
		return ref("DynamicBoolean")
	case KEnum:
		return map[string]any{"type": "string", "enum": p.Enum}
	case KChild:
		return ref("Child")
	case KChildren:
		return ref("ChildList")
	case KAction:
		return ref("Action")
	case KGroup:
		return map[string]any{"type": "string", "pattern": fmt.Sprintf("^[a-z0-9-]{0,%d}$", MaxGroup)}
	case KLitNumber:
		if p.Whole {
			return map[string]any{"type": "integer", "minimum": 1}
		}
		return map[string]any{"type": "number"}
	case KLitBool:
		return map[string]any{"type": "boolean"}
	case KStringList:
		if p.FilePaths {
			return map[string]any{"allOf": []any{ref("DynamicStringList"), map[string]any{
				"if":   map[string]any{"type": "array"},
				"then": map[string]any{"items": filePathSchema()},
			}}}
		}
		return ref("DynamicStringList")
	case KOptions:
		if p.FilePaths {
			return pairs(0, MaxOptions, "label", "value", filePathSchema())
		}
		return pairs(0, MaxOptions, "label", "value", map[string]any{"type": "string"})
	case KTabs:
		return pairs(1, MaxTabs, "title", "child", ref("Child"))
	case KChecks:
		return map[string]any{"type": "array", "maxItems": MaxChecks, "items": ref("CheckRule")}
	case KImage:
		return map[string]any{"type": "string", "pattern": "^data:image/(png|jpeg);base64,[A-Za-z0-9+/]*={0,2}$",
			"maxLength": MaxDataURL}
	case KAccess:
		return ref("AccessibilityAttributes")
	case KIcon:
		return map[string]any{"oneOf": []any{
			map[string]any{"type": "string", "enum": p.Enum},
			map[string]any{"type": "object", "properties": map[string]any{IconSVGPath: ref("DynamicString")},
				"required": []string{IconSVGPath}, "additionalProperties": false},
			ref("DataBinding"),
		}}
	}
	panic(fmt.Sprintf("a2ui: no schema for the property kind %d", p.Kind)) // a kind without a case is a bug of this file
}

// The patterns of a FileChooser's paths (files.go): no control
// character, C0, DEL or C1, and for a directory a "/" at the end.
// maxLength counts code points, so it is looser than IsFilePath's
// bound in bytes: the checker refuses more than the schema.
const (
	filePathPattern = "^[^\\u0000-\\u001f\\u007f-\\u009f]+$"
	dirPathPattern  = "^[^\\u0000-\\u001f\\u007f-\\u009f]*/$"
)

func filePathSchema() map[string]any {
	return map[string]any{"type": "string", "pattern": filePathPattern, "maxLength": tlv.MaxString}
}

// CatalogJSON is catalog v1 as an A2UI catalog document [A2UI
// catalog_definition.json]: a JSON Schema for each component, with the
// kinds of its properties as references to A2UI's common_types.json. An
// agent reads it to learn what it may send, and its descriptions carry
// the rules of ui.md §10. docs/spec/catalog.json is this output, and a
// test keeps it so (ui.md §7) [S13 §3.2].
//
// The schema is looser than CheckJSONLine where a JSON Schema cannot say
// a rule simply, for example the return type of a call in its place, or a
// binding's path, which CheckJSONLine holds to RFC 6901. The checker
// refuses more than the schema; it never takes what the schema refuses.
func CatalogJSON() []byte {
	comps := map[string]any{}
	var anyOf []any
	for _, c := range Catalog {
		props := map[string]any{"component": map[string]any{"const": c.Name}}
		required := []string{"component"}
		for _, p := range c.Props {
			s := propSchema(p)
			s["description"] = p.Doc
			props[p.Name] = s
			if p.Critical {
				required = append(required, p.Name)
			}
		}
		comps[c.Name] = map[string]any{"type": "object", "description": c.Doc, "properties": props, "required": required}
		anyOf = append(anyOf, map[string]any{"$ref": "#/components/" + c.Name})
	}
	fns, anyFn := functionSchemas()
	doc := map[string]any{
		"$schema":         "https://json-schema.org/draft/2020-12/schema",
		"$id":             CatalogID + "/catalog.json",
		"catalogId":       CatalogID,
		"protocolVersion": uisock.Version,
		"title":           "mosey catalog v1",
		"instructions": "Surfaces for mosey (docs/spec/ui.md). " +
			"Terminal and Surfaces are for the local layout only: mosey refuses them from a program. " +
			"createSurface.metadata.extensions may hold mosey_group, mosey_label, mosey_keys and mosey_frame; " +
			"mosey owns the prefix mosey_. " +
			"The local layout (layout.jsonl) may also hold mosey_mode, \"separate\" (the default) or \"combined\", " +
			"and root must reach exactly one Terminal. " +
			"mosey also takes A2UI's basic catalog, " + BasicCatalogID + ": this catalog restates its components and functions, " +
			"with Terminal, Surfaces, ColorPicker, ProgressBar and FileChooser as mosey's own, which the basic catalog id does not take. " +
			"A surface's catalogId, a component's @catalogId and a call's catalogId each name one of the two; " +
			"an item with no id takes the surface's, and an item with neither is refused. " +
			"Video and AudioPlayer are not supported yet. " +
			"A component's @metadata is taken and ignored. " +
			"A dynamic value may call a function of this catalog's functions, which the renderer evaluates; code never crosses the wire. " +
			"An action is an event to the surface's owner. " +
			"Bind the subject's id into an action's context, and in a list bind a row's value, never its position. " +
			"Page large data: send the rows that show. One surface is at most 16 KiB in mosey's binary form. " +
			"Write compact JSON, with no white space between tokens and no escape that JSON does not need: " +
			"a line over 256 KiB closes the connection, even when its surface would fit.",
		"components": comps,
		"functions":  fns,
		"$defs": map[string]any{
			"anyComponent": map[string]any{"oneOf": anyOf, "discriminator": map[string]any{"propertyName": "component"}},
			"anyFunction":  map[string]any{"oneOf": anyFn},
		},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		panic(fmt.Sprint("a2ui: the catalog document: ", err)) // only maps, slices, strings and bools
	}
	return append(b, '\n')
}
