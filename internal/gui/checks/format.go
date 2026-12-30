package checks

import (
	"errors"
	"math"
	"math/bits"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/currency"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/number"

	"github.com/danielbodart/mosey/internal/ui/a2ui"
)

// The bounds of the format functions' arguments.
const (
	// MaxDecimals is the most fraction digits that formatNumber and
	// formatCurrency show [ECMA-402 §15.1.3, SetNumberFormatDigitOptions:
	// a fraction digit count above 100 is a RangeError].
	MaxDecimals = 100
	// defaultDecimals is how many fraction digits formatNumber shows at
	// most when the call gives no decimals [ECMA-402 §15.1.3: the
	// maximumFractionDigits of the decimal style is 3, its minimum 0].
	defaultDecimals = 3
	// currencyDecimals is formatCurrency's decimals when the call gives
	// none [A2UI web_core executeFormatCurrency and the Python
	// _format_currency: 2].
	currencyDecimals = 2
)

// DefaultLocale is the locale of the format functions when the user's
// names none, names C or POSIX, or names one that golang.org/x/text has no
// data for [A2UI web_core DEFAULT_LOCALE and resolveLocale: "en-US", "so
// formatting output is consistent across machines"].
var DefaultLocale = language.AmericanEnglish

// tag is the language.Tag of the BCP 47 tag s (userenv.LocaleTag), or
// DefaultLocale. A tag that parses but whose language x/text has no data
// for falls back too, as A2UI's does when Intl has no data for it: x/text
// would format it as its root locale, not as en-US.
func tag(s string) language.Tag {
	if s == "" {
		return DefaultLocale
	}
	t, err := language.Parse(s)
	if err != nil {
		return DefaultLocale
	}
	if i, _ := language.CompactIndex(t); i == 0 { // 0 is und, the root
		return DefaultLocale
	}
	return t
}

// textState is the fmt.State that x/text's formatters write to, with the
// language that they format for: the Language method makes it the
// format.State that x/text asks its State for. It saves a
// golang.org/x/text/message.Printer, which would bring its catalogs.
type textState struct {
	b   strings.Builder
	tag language.Tag
}

func (s *textState) Write(p []byte) (int, error) { return s.b.Write(p) }
func (s *textState) Width() (int, bool)          { return 0, false }
func (s *textState) Precision() (int, bool)      { return 0, false }
func (s *textState) Flag(int) bool               { return false }
func (s *textState) Language() language.Tag      { return s.tag }

// decimals is a call's decimals: def when the call gives none or null,
// and otherwise a number from 0 to MaxDecimals, rounded down [ECMA-402
// §9.2.12, GetNumberOption: a value that is not a number, or is out of
// range, is a RangeError, and the value is then floored; A2UI web_core:
// a decimals that is a string fails].
func decimals(v a2ui.Value, had bool, def int) (int, error) {
	if !had || v.Kind == a2ui.Null {
		return def, nil
	}
	if v.Kind != a2ui.Number || math.IsNaN(v.N) || v.N < 0 || v.N > MaxDecimals {
		return 0, errors.New("decimals that is not a number from 0 to 100")
	}
	return int(math.Floor(v.N)), nil
}

// grouping is a call's grouping: true when the call gives none or null
// [A2UI catalog: "Defaults to true"; the Python _format_number: None is
// true], and otherwise the value coerced as a DynamicBoolean [A2UI
// conformance: v10_validation_result_coerced_in_format_number_grouping].
func grouping(v a2ui.Value, had bool) bool {
	if !had || v.Kind == a2ui.Null {
		return true
	}
	return Bool(v)
}

// digits is x in the locale t with d fraction digits, as x/text writes
// a decimal: the locale's digits, marks, grouping and minus sign. min is
// the least fraction digits: d for a call that gives decimals, and 0
// for formatNumber's default.
func digits(t language.Tag, x float64, min, d int, group bool) string {
	opts := []number.Option{number.MinFractionDigits(min), number.MaxFractionDigits(d)}
	if !group {
		opts = append(opts, number.NoSeparator())
	}
	s := &textState{tag: t}
	number.Decimal(ecmaTie(x, d), opts...).Format(s, 'v')
	return s.b.String()
}

// ecmaTie is x, moved so that x/text rounds it to d fraction digits as
// ECMA-402 does. x/text rounds the exact value of x, as ECMA-402 does,
// but to even on a tie, where ECMA-402 takes the larger magnitude
// [ECMA-402 §15.5.8, ToRawFixed: "If there are two such n, pick the
// larger n", for the magnitude; so 0.125 is 0.13 and 2.5 is 3]. Only an
// exact tie differs, so only a tie moves, to the next float away from
// zero, which rounds the same way everywhere else. -0 is the smallest
// negative float, so that x/text writes its minus sign as Intl does
// ("-0").
func ecmaTie(x float64, d int) float64 {
	if x == 0 {
		if math.Signbit(x) {
			return -math.SmallestNonzeroFloat64
		}
		return x
	}
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return x
	}
	a := math.Abs(x)
	// a = m × 2^(e-53) with m an integer of 53 bits. With m odd, a has
	// exactly k = 53-e fraction bits, so its exact decimal has exactly k
	// fraction digits, the last a 5: it is a tie at d digits when k is
	// d+1.
	frac, e := math.Frexp(a)
	m := uint64(frac * (1 << 53))
	k := 53 - e - bits.TrailingZeros64(m)
	if k != d+1 {
		return x
	}
	return math.Copysign(math.Nextafter(a, math.Inf(1)), x)
}

// formatNumber is A2UI's formatNumber [A2UI catalogs/basic/v1
// catalog.json, "formatNumber"; web_core executeFormatNumber]: the value
// as a number in the locale, with decimals fraction digits, or up to 3,
// and with the locale's grouping unless grouping is false. A value that
// is not a finite number gives "".
func formatNumber(t language.Tag, value, dec a2ui.Value, hasDec bool, grp a2ui.Value, hasGrp bool) (string, error) {
	d, err := decimals(dec, hasDec, -1)
	if err != nil {
		return "", err
	}
	min := d
	if d < 0 {
		min, d = 0, defaultDecimals
	}
	x, ok := Number(value)
	if !ok {
		return "", nil
	}
	return digits(t, x, min, d, grouping(grp, hasGrp)), nil
}

// formatCurrency is A2UI's formatCurrency [A2UI catalog.json,
// "formatCurrency"; web_core executeFormatCurrency]: the amount in the
// locale with the currency's symbol, and decimals fraction digits, 2 by
// default. A value that is not a finite number gives "".
//
// The code must be three ASCII letters [ISO 4217 §6.1], in any case,
// and is upper-cased, as A2UI's is. A2UI writes any other code as it is;
// mosey refuses it, so the call fails. A code of three letters that is not
// assigned is its own symbol, as Intl writes "XYZ".
//
// x/text has the symbols, the digits and the marks, but not CLDR's
// currency patterns: its own currency format writes "symbol amount" for
// every locale. mosey writes every locale in the pattern of A2UI's
// default locale, en-US, "¤#,##0.00": the minus sign, the symbol, then
// the amount. CLDR's currencySpacing puts a no-break space between a
// symbol that ends in a letter or a digit and the amount, as in
// "CHF 1,234.56" [Unicode TR35 Part 3 §4, "Currencies"; CLDR root
// currencySpacing: currencyMatch [[:^S:]&[:^Z:]], insertBetween U+00A0].
func formatCurrency(t language.Tag, value, code, dec a2ui.Value, hasDec bool, grp a2ui.Value, hasGrp bool) (string, error) {
	if code.Kind != a2ui.String {
		return "", errors.New("a currency that is not a string")
	}
	if len(code.S) != 3 || !isLetter(code.S[0]) || !isLetter(code.S[1]) || !isLetter(code.S[2]) {
		return "", errors.New("a currency that is not 3 letters (ISO 4217)")
	}
	iso := strings.ToUpper(code.S)
	d, err := decimals(dec, hasDec, currencyDecimals)
	if err != nil {
		return "", err
	}
	x, ok := Number(value)
	if !ok {
		return "", nil
	}
	sym := iso
	if u, err := currency.ParseISO(iso); err == nil {
		s := &textState{tag: t}
		currency.Symbol(u).Format(s, 'v')
		sym = s.b.String()
	}
	group := grouping(grp, hasGrp)
	amount := digits(t, math.Abs(x), d, d, group)
	sign := ""
	if math.Signbit(x) {
		// The locale's minus sign and its marks: what the negative amount
		// has in front of the positive one.
		sign = strings.TrimSuffix(digits(t, x, d, d, group), amount)
	}
	if r, _ := utf8.DecodeLastRuneInString(sym); !unicode.IsSymbol(r) && !unicode.Is(unicode.Z, r) {
		sym += "\u00a0"
	}
	return sign + sym + amount, nil
}

// pluralize is A2UI's pluralize [A2UI catalog.json, "pluralize";
// web_core executePluralize]: the form of the count's CLDR plural
// category in the locale, or other when the call has no form for it. A
// call's zero, one or two form wins for exactly 0, 1 or 2, before CLDR's
// rules, and an empty form is a form [A2UI conformance:
// pluralize_explicit_zero, _two and _empty_string]. A count that is not a
// finite number is other. A form that is null is absent, as a binding
// that finds nothing is (Env.value).
func pluralize(t language.Tag, value a2ui.Value, form func(string) (a2ui.Value, bool)) (string, error) {
	x, ok := Number(value)
	category := "other"
	explicit := func(name string, n float64) bool {
		v, had := form(name)
		return ok && x == n && had && v.Kind != a2ui.Null
	}
	switch {
	case explicit("zero", 0):
		category = "zero"
	case explicit("one", 1):
		category = "one"
	case explicit("two", 2):
		category = "two"
	case ok:
		category = cldrCategory(t, x)
	}
	v, had := form(category)
	if !had || v.Kind == a2ui.Null {
		if v, had = form("other"); !had || v.Kind == a2ui.Null {
			return "", nil
		}
	}
	s, ok := jsString(v, MaxString)
	if !ok {
		return "", ErrTooLong
	}
	return s, nil
}

// cldrCategory is the CLDR cardinal plural category of x in the
// locale t, as Intl.PluralRules selects it by default [ECMA-402 §16.1:
// minimumFractionDigits 0 and maximumFractionDigits 3; Unicode TR35
// Part 3 §5, "Plural rules", for the operands]: x is rounded to 3
// fraction digits as ECMA-402 rounds, its trailing zeros dropped, and its
// magnitude gives the operands i, v and f.
func cldrCategory(t language.Tag, x float64) string {
	a := math.Abs(ecmaTie(x, defaultDecimals))
	// strconv rounds the exact value, as ECMA-402 does, and ecmaTie has
	// moved a tie.
	s := strconv.FormatFloat(a, 'f', defaultDecimals, 64)
	intPart, fracPart, _ := strings.Cut(s, ".")
	fracPart = strings.TrimRight(fracPart, "0")
	v := len(fracPart)
	f := 0
	for _, c := range []byte(fracPart) {
		f = f*10 + int(c-'0')
	}
	i := operandI(intPart)
	switch plural.Cardinal.MatchPlural(t, i, v, v, f, f) {
	case plural.Zero:
		return "zero"
	case plural.One:
		return "one"
	case plural.Two:
		return "two"
	case plural.Few:
		return "few"
	case plural.Many:
		return "many"
	}
	return "other"
}

// operandI is the integer digits as an int for MatchPlural. An integer
// of more than 18 digits is 10^18 plus its last 18 digits: CLDR's rules
// test i only by its value up to a few digits and by i % 10^k for k up to
// 6, which this keeps, with i still not 0.
func operandI(digits string) int {
	if len(digits) > 18 {
		digits = "1" + digits[len(digits)-18:]
	}
	i := 0
	for _, c := range []byte(digits) {
		i = i*10 + int(c-'0')
	}
	return i
}

func isLetter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }
