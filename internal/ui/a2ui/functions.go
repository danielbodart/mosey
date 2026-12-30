package a2ui

// The functions of catalog v1: a fixed set beside the catalog, which a
// surface names by name in JSON and by code on the wire. Code never
// crosses the wire [D: Dan, 2026-12-26, B8 of
// docs/plans/base-catalog-and-themes.md]. The set is the full A2UI v1.0
// basic set (B9), with the parameters and return types of A2UI's basic
// catalog [A2UI catalogs/basic/v1/catalog.json, commit aaf3b14]. The
// client evaluates them, and the server never does (§3.4 of the plan).

// ArgType is the type of a function's parameter.
type ArgType uint8

const (
	// ArgAny is A2UI's DynamicValue: a literal of any type, a binding or
	// a call.
	ArgAny ArgType = iota + 1
	// ArgString is A2UI's DynamicString.
	ArgString
	// ArgNumber is A2UI's DynamicNumber.
	ArgNumber
	// ArgBool is A2UI's DynamicBoolean.
	ArgBool
	// ArgBools is a list of A2UI DynamicBooleans, at least two.
	ArgBools
	// ArgPattern is a literal string: a regular expression.
	ArgPattern
	// ArgCount is a literal whole number, 0 or more.
	ArgCount
	// ArgLitNumber is a literal number.
	ArgLitNumber
)

// ReturnType is what a function gives, as A2UI's catalog_definition.json
// names it.
type ReturnType uint8

const (
	ReturnBool ReturnType = iota + 1
	ReturnValidation
	ReturnString
	ReturnVoid
	// ReturnNumber is what @index gives [A2UI common_types.json,
	// IndexSystemFunction].
	ReturnNumber
)

// returnNames are A2UI's names of the return types.
var returnNames = map[ReturnType]string{ReturnBool: "boolean", ReturnValidation: "validationResult",
	ReturnString: "string", ReturnVoid: "void", ReturnNumber: "number"}

// ParamDef is one parameter of a function.
type ParamDef struct {
	Name string
	// Index is the parameter's number on the wire, from 1 in table order.
	Index    uint8
	Type     ArgType
	Required bool
	Doc      string
}

// FunctionDef is one function of the set.
type FunctionDef struct {
	Name string
	// Code is the function's number on the wire.
	Code    uint8
	Params  []ParamDef
	Returns ReturnType
	// OneOf names parameters of which a call has at least one, as
	// length and numeric need a min or a max [A2UI].
	OneOf []string
	// UserActivation says that the function runs only on a press, never
	// on a change of data [A2UI requiresUserActivation] (§3.4 of the
	// plan: openUrl).
	UserActivation bool
	// System marks a system function of A2UI, such as @index: it belongs
	// to no catalog, so a call to it takes no catalog and catalog.json
	// does not list it [A2UI a2ui_protocol.md, "Reserved Protocol
	// Directives"].
	System bool
	Doc    string
}

// The texts of the parameters that several functions share.
const (
	docValueString = "The string to check."
	docDecimals    = "The number of decimal places to show."
	docGrouping    = "If true, uses grouping separators (e.g. '1,000'). Defaults to true."
)

// Functions is the function set of catalog v1 (B9). The codes and the
// indexes never change; a new function or parameter is only appended.
var Functions = []FunctionDef{
	{Name: "required", Code: 1, Returns: ReturnValidation,
		Doc: "Checks that the value is not null, absent, or empty.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgAny, Required: true, Doc: "The value to check."}}},
	{Name: "regex", Code: 2, Returns: ReturnValidation,
		Doc: "Checks that the value matches a regular expression.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgString, Required: true, Doc: docValueString},
			{Name: "pattern", Index: 2, Type: ArgPattern, Required: true,
				Doc: "The regular expression in A2UI's regex dialect, at most 256 code points. mosey refuses a lookahead, which Go's RE2 does not have."}}},
	{Name: "length", Code: 3, Returns: ReturnValidation, OneOf: []string{"min", "max"},
		Doc: "Checks the length of a string.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgString, Required: true, Doc: docValueString},
			{Name: "min", Index: 2, Type: ArgCount, Doc: "The minimum allowed length."},
			{Name: "max", Index: 3, Type: ArgCount, Doc: "The maximum allowed length."}}},
	{Name: "numeric", Code: 4, Returns: ReturnValidation, OneOf: []string{"min", "max"},
		Doc: "Checks the range of a number.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgNumber, Required: true, Doc: "The number to check."},
			{Name: "min", Index: 2, Type: ArgLitNumber, Doc: "The minimum allowed value."},
			{Name: "max", Index: 3, Type: ArgLitNumber, Doc: "The maximum allowed value."}}},
	{Name: "email", Code: 5, Returns: ReturnValidation,
		Doc: "Checks that the value is an email address.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgString, Required: true, Doc: docValueString}}},
	{Name: "and", Code: 6, Returns: ReturnBool,
		Doc: "The logical AND of a list of booleans.",
		Params: []ParamDef{
			{Name: "values", Index: 1, Type: ArgBools, Required: true, Doc: "The booleans, 2 to 8."}}},
	{Name: "or", Code: 7, Returns: ReturnBool,
		Doc: "The logical OR of a list of booleans.",
		Params: []ParamDef{
			{Name: "values", Index: 1, Type: ArgBools, Required: true, Doc: "The booleans, 2 to 8."}}},
	{Name: "not", Code: 8, Returns: ReturnBool,
		Doc: "The logical NOT of a boolean.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgBool, Required: true, Doc: "The boolean to negate."}}},
	{Name: "formatString", Code: 9, Returns: ReturnString,
		Doc: "Interpolates data model values into a string: ${/absolute/path} or ${relative/path}. Escape a literal ${ as \\${.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgString, Required: true, Doc: "The template."}}},
	{Name: "formatNumber", Code: 10, Returns: ReturnString,
		Doc: "Formats a number with grouping and a number of decimal places.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgNumber, Required: true, Doc: "The number to format."},
			{Name: "decimals", Index: 2, Type: ArgNumber, Doc: docDecimals},
			{Name: "grouping", Index: 3, Type: ArgBool, Doc: docGrouping}}},
	{Name: "formatCurrency", Code: 11, Returns: ReturnString,
		Doc: "Formats a number as an amount of a currency.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgNumber, Required: true, Doc: "The amount."},
			{Name: "currency", Index: 2, Type: ArgString, Required: true, Doc: "The ISO 4217 currency code, such as 'EUR'."},
			{Name: "decimals", Index: 3, Type: ArgNumber, Doc: docDecimals},
			{Name: "grouping", Index: 4, Type: ArgBool, Doc: docGrouping}}},
	{Name: "formatDate", Code: 12, Returns: ReturnString,
		Doc: "Formats a timestamp with a Unicode TR35 date pattern, such as 'MMM dd, yyyy' or 'HH:mm'.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgAny, Required: true, Doc: "The date to format."},
			{Name: "format", Index: 2, Type: ArgString, Required: true, Doc: "The TR35 pattern."}}},
	{Name: "pluralize", Code: 13, Returns: ReturnString,
		Doc: "The string for the CLDR plural category of a count. For English, give one and other.",
		Params: []ParamDef{
			{Name: "value", Index: 1, Type: ArgNumber, Required: true, Doc: "The count."},
			{Name: "zero", Index: 2, Type: ArgString, Doc: "The string for the category zero."},
			{Name: "one", Index: 3, Type: ArgString, Doc: "The string for the category one."},
			{Name: "two", Index: 4, Type: ArgString, Doc: "The string for the category two."},
			{Name: "few", Index: 5, Type: ArgString, Doc: "The string for the category few."},
			{Name: "many", Index: 6, Type: ArgString, Doc: "The string for the category many."},
			{Name: "other", Index: 7, Type: ArgString, Required: true, Doc: "The string for every other count."}}},
	{Name: "openUrl", Code: 14, Returns: ReturnVoid, UserActivation: true,
		Doc: "Opens a URL by the link policy of moseygui, only on a press.",
		Params: []ParamDef{
			{Name: "url", Index: 1, Type: ArgString, Required: true, Doc: "The URL to open."}}},
	// @index is A2UI's system function, not a function of the basic
	// catalog: the row's place in the list of the innermost template,
	// from 0 [A2UI a2ui_protocol.md, "The @index function"; B27 of
	// docs/plans/base-catalog-and-themes.md]. Its args are optional.
	{Name: "@index", Code: 15, Returns: ReturnNumber, System: true,
		Doc: "The 0-based index of the current item of a List template.",
		Params: []ParamDef{
			{Name: "offset", Index: 1, Type: ArgNumber, Doc: "Added to the index; 1 gives 1-based indexing. Defaults to 0."}}},
}

var (
	fnByName = map[string]*FunctionDef{}
	fnByCode = map[uint8]*FunctionDef{}
)

func init() {
	for i := range Functions {
		f := &Functions[i]
		fnByName[f.Name] = f
		fnByCode[f.Code] = f
	}
}

// LookupFunction finds a function by its JSON name.
func LookupFunction(name string) (*FunctionDef, bool) {
	f, ok := fnByName[name]
	return f, ok
}

// LookupFunctionCode finds a function by its wire code.
func LookupFunctionCode(code uint8) (*FunctionDef, bool) {
	f, ok := fnByCode[code]
	return f, ok
}

// Param finds a parameter of f by its JSON name.
func (f *FunctionDef) Param(name string) (*ParamDef, bool) {
	for i := range f.Params {
		if f.Params[i].Name == name {
			return &f.Params[i], true
		}
	}
	return nil, false
}

// ParamByIndex finds a parameter of f by its wire index.
func (f *FunctionDef) ParamByIndex(index uint8) (*ParamDef, bool) {
	for i := range f.Params {
		if f.Params[i].Index == index {
			return &f.Params[i], true
		}
	}
	return nil, false
}

// functionSchemas is the functions map of catalog.json: for each
// function, the schema of a call to it, in the form of A2UI's
// catalog_definition.json FunctionDefinition.
func functionSchemas() (map[string]any, []any) {
	fns := map[string]any{}
	var anyOf []any
	for _, f := range Functions {
		if f.System {
			continue // A2UI's catalog.json lists no system function
		}
		props := map[string]any{}
		var required []string
		for _, p := range f.Params {
			s := paramSchema(p.Type)
			s["description"] = p.Doc
			props[p.Name] = s
			if p.Required {
				required = append(required, p.Name)
			}
		}
		args := map[string]any{"type": "object", "properties": props, "required": required, "unevaluatedProperties": false}
		if len(f.OneOf) > 0 {
			var one []any
			for _, n := range f.OneOf {
				one = append(one, map[string]any{"required": []string{n}})
			}
			args["anyOf"] = one
		}
		s := map[string]any{
			"type":        "object",
			"description": f.Doc,
			"returnType":  returnNames[f.Returns],
			"properties":  map[string]any{"@call": map[string]any{"const": f.Name}, "args": args},
			"required":    []string{"@call", "args"},
		}
		if f.UserActivation {
			s["requiresUserActivation"] = true
		}
		fns[f.Name] = s
		anyOf = append(anyOf, map[string]any{"$ref": "#/functions/" + f.Name})
	}
	return fns, anyOf
}

// paramSchema is the JSON Schema of a parameter of the type t, without
// its description.
func paramSchema(t ArgType) map[string]any {
	ref := func(name string) map[string]any { return map[string]any{"$ref": commonTypes + name} }
	switch t {
	case ArgAny:
		return ref("DynamicValue")
	case ArgString:
		return ref("DynamicString")
	case ArgNumber:
		return ref("DynamicNumber")
	case ArgBool:
		return ref("DynamicBoolean")
	case ArgBools:
		return map[string]any{"type": "array", "items": ref("DynamicBoolean"), "minItems": 2, "maxItems": MaxCallArgs}
	case ArgPattern:
		return map[string]any{"type": "string", "maxLength": MaxPattern}
	case ArgCount:
		return map[string]any{"type": "integer", "minimum": 0}
	case ArgLitNumber:
		return map[string]any{"type": "number"}
	}
	panic("a2ui: no schema for the argument type") // a type without a case is a bug of this file
}
