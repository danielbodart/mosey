package atspi

// The names and numbers of AT-SPI 2 on D-Bus. The numbers are the
// enumerations of at-spi2-core's atspi-constants.h (AtspiRole,
// AtspiStateType, AtspiCoordType, AtspiTextBoundaryType,
// AtspiTextGranularity, AtspiComponentLayer), version 2.60.7, which
// nixpkgs has at the flake's pin. They are a protocol: they do not change.

// The object paths.
const (
	// PathPrefix starts the path of each object of the application.
	PathPrefix = "/org/a11y/atspi/accessible/"
	// RootPath is the application's own object, which the registry
	// embeds.
	RootPath = PathPrefix + "root"
	// NullPath names no object, for example the parent of an
	// application that is not embedded.
	NullPath = "/org/a11y/atspi/null"
	// CachePath is the application's cache of its objects, which
	// libatspi asks for when it finds the application.
	CachePath = "/org/a11y/atspi/cache"
)

// The interfaces.
const (
	IfaceAccessible  = "org.a11y.atspi.Accessible"
	IfaceApplication = "org.a11y.atspi.Application"
	IfaceComponent   = "org.a11y.atspi.Component"
	IfaceAction      = "org.a11y.atspi.Action"
	IfaceText        = "org.a11y.atspi.Text"
	IfaceProperties  = "org.freedesktop.DBus.Properties"
	IfaceCache       = "org.a11y.atspi.Cache"
	// The events' interfaces.
	EventObject = "org.a11y.atspi.Event.Object"
	EventWindow = "org.a11y.atspi.Event.Window"
)

// The bus names and the objects outside the application.
const (
	// Registry is the registry's bus name. Its Socket is at RootPath.
	Registry    = "org.a11y.atspi.Registry"
	IfaceSocket = "org.a11y.atspi.Socket"
	// A11yBus is the service on the session bus that gives the
	// accessibility bus's address, at A11yBusPath, and its status.
	A11yBus      = "org.a11y.Bus"
	A11yBusPath  = "/org/a11y/bus"
	IfaceA11yBus = "org.a11y.Bus"
	IfaceStatus  = "org.a11y.Status"
)

// Role is an object's role: what it is to a screen reader.
type Role uint32

// The roles that moseygui uses.
const (
	RoleCheckBox     Role = 7
	RoleColorChooser Role = 9
	RoleFileChooser  Role = 19
	RoleComboBox     Role = 11
	RoleDateEditor   Role = 12
	RoleDialog       Role = 16
	RoleFrame        Role = 23
	RoleIcon         Role = 26
	RoleImage        Role = 27
	RoleLabel        Role = 29
	RoleList         Role = 31
	RoleListItem     Role = 32
	RolePageTab      Role = 37
	RolePageTabList  Role = 38
	RolePanel        Role = 39
	RolePasswordText Role = 40
	RoleProgressBar  Role = 42
	RoleButton       Role = 43
	RoleRadioButton  Role = 44
	RoleSeparator    Role = 50
	RoleSlider       Role = 51
	RoleTerminal     Role = 60
	RoleToggleButton Role = 62
	RoleApplication  Role = 75
	RoleEntry        Role = 79
	RoleListBox      Role = 98
	RoleAudio        Role = 106
	RoleVideo        Role = 107
)

// roleNames are the roles' names, as libatspi's atspi_role_get_name
// gives them. moseygui gives the same as the localized name: it has no
// translations.
var roleNames = map[Role]string{
	RoleCheckBox:     "check box",
	RoleComboBox:     "combo box",
	RoleDateEditor:   "date editor",
	RoleDialog:       "dialog",
	RoleFrame:        "frame",
	RoleIcon:         "icon",
	RoleImage:        "image",
	RoleLabel:        "label",
	RoleList:         "list",
	RoleListItem:     "list item",
	RolePageTab:      "page tab",
	RolePageTabList:  "page tab list",
	RolePanel:        "panel",
	RolePasswordText: "password text",
	RoleProgressBar:  "progress bar",
	RoleButton:       "button",
	RoleRadioButton:  "radio button",
	RoleSeparator:    "separator",
	RoleSlider:       "slider",
	RoleTerminal:     "terminal",
	RoleToggleButton: "toggle button",
	RoleApplication:  "application",
	RoleEntry:        "entry",
	RoleListBox:      "list box",
	RoleAudio:        "audio",
	RoleVideo:        "video",
}

// String is the role's name.
func (r Role) String() string { return roleNames[r] }

// State is one state of an object: its bit in the state set.
type State uint

// The states that moseygui uses.
const (
	StateActive    State = 1
	StateChecked   State = 4
	StateEditable  State = 7
	StateEnabled   State = 8
	StateFocusable State = 11
	StateFocused   State = 12
	// StateModal: the open dialog of a Modal, which holds the keys
	// until it closes.
	StateModal     State = 16
	StateMultiLine State = 17
	// StateMultiSelectable: a list box in which the user can choose
	// more than one option, a ChoicePicker of multipleSelection.
	StateMultiSelectable State = 18
	StateResizable       State = 21
	// StateSelectable and StateSelected: a page tab of a Tabs, and the
	// active one.
	StateSelectable State = 22
	StateSelected   State = 23
	StateSensitive  State = 24
	StateShowing    State = 25
	StateSingleLine State = 26
	StateVisible    State = 30
	// StateIndeterminate: an indeterminate ProgressBar, which has no
	// value.
	StateIndeterminate State = 32
	// StateInvalidEntry: a number TextField whose text is no number.
	StateInvalidEntry State = 36
	StateCheckable    State = 41
)

// stateNames are the states' names in a StateChanged event's detail.
var stateNames = map[State]string{
	StateActive:          "active",
	StateChecked:         "checked",
	StateEditable:        "editable",
	StateEnabled:         "enabled",
	StateFocusable:       "focusable",
	StateFocused:         "focused",
	StateMultiSelectable: "multiselectable",
	StateModal:           "modal",
	StateMultiLine:       "multi-line",
	StateResizable:       "resizable",
	StateSelectable:      "selectable",
	StateSelected:        "selected",
	StateSensitive:       "sensitive",
	StateShowing:         "showing",
	StateSingleLine:      "single-line",
	StateVisible:         "visible",
	StateIndeterminate:   "indeterminate",
	StateInvalidEntry:    "invalid-entry",
	StateCheckable:       "checkable",
}

// States is a set of states.
type States uint64

// With is s with each of add.
func (s States) With(add ...State) States {
	for _, a := range add {
		s |= 1 << a
	}
	return s
}

// Has says whether s holds st.
func (s States) Has(st State) bool { return s&(1<<st) != 0 }

// Wire is s as GetState gives it: two 32-bit words, low first.
func (s States) Wire() []uint32 { return []uint32{uint32(s), uint32(s >> 32)} }

// The coordinate types of Component.
const (
	CoordScreen uint32 = 0
	CoordWindow uint32 = 1
	CoordParent uint32 = 2
)

// The layers of Component.GetLayer.
const (
	LayerWidget uint32 = 3
	LayerWindow uint32 = 7
)

// The text boundaries of GetTextAtOffset and its kin.
const (
	BoundaryChar          uint32 = 0
	BoundaryWordStart     uint32 = 1
	BoundaryWordEnd       uint32 = 2
	BoundarySentenceStart uint32 = 3
	BoundarySentenceEnd   uint32 = 4
	BoundaryLineStart     uint32 = 5
	BoundaryLineEnd       uint32 = 6
)

// The granularities of GetStringAtOffset.
const (
	GranularityChar      uint32 = 0
	GranularityWord      uint32 = 1
	GranularitySentence  uint32 = 2
	GranularityLine      uint32 = 3
	GranularityParagraph uint32 = 4
)

// The D-Bus errors that a refused call gets.
const (
	ErrInvalidArgs      = "org.freedesktop.DBus.Error.InvalidArgs"
	ErrUnknownMethod    = "org.freedesktop.DBus.Error.UnknownMethod"
	ErrUnknownObject    = "org.freedesktop.DBus.Error.UnknownObject"
	ErrUnknownInterface = "org.freedesktop.DBus.Error.UnknownInterface"
	ErrUnknownProperty  = "org.freedesktop.DBus.Error.UnknownProperty"
	ErrPropertyReadOnly = "org.freedesktop.DBus.Error.PropertyReadOnly"
)

// Error is a refused call: a D-Bus error's name and its message.
type Error struct {
	Name    string
	Message string
}

func (e *Error) Error() string { return e.Name + ": " + e.Message }

func refuse(name, format string) *Error { return &Error{Name: name, Message: format} }
