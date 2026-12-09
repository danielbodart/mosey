// Package a2ui is spike S13's model of A2UI v1.0 (a2ui.org): surfaces
// made of a flat list of components from a catalog, a JSON data model that
// components bind to with JSON Pointers, and the messages that change
// them. It holds mosey's catalog (catalog.go), the messages and their
// checks (model.go), and the state a peer keeps (surface.go), whose diff
// is itself a batch of A2UI messages. The encodings are packages of their
// own: ajson (A2UI's JSON), cborwire and tlv.
//
// Written from the A2UI v1.0 specification and its JSON schemas; no A2UI
// code is copied. It is a record, not production code (AGENTS.md).
package a2ui
