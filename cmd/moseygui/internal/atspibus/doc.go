// Package atspibus puts moseygui's accessibility model
// (internal/gui/atspi) on the accessibility bus, with godbus, so that a
// screen reader such as Orca reads the windows and acts on them
// (docs/spec/accessibility.md).
//
// It is in moseygui's module, not the root one, so that the static mosey
// binary does not link godbus. It has no cgo, so its tests run with the
// rest (mise run test).
//
// The package does only the bus's part: it finds the bus, embeds the
// application with the registry, answers each method call through the
// model, and sends the model's events as signals. The model decides what
// each call gives and refuses: every call is from any process on the
// bus. The signature of each call is checked here, against the model's,
// before godbus stores any argument.
//
// Watch follows Qt's rule for when the bridge is on: when
// AT_SPI_BUS_ADDRESS is set, or while the session bus's org.a11y.Status
// says that IsEnabled or ScreenReaderEnabled is true. The patterns are
// those of gokit's dbusx: signals in the order that the bus sent them,
// each signal's body checked before it is read, and a fake bus for the
// tests.
package atspibus
