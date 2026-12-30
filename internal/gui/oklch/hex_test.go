package oklch

import (
	"image/color"
	"testing"
)

func TestParseHexTakesEitherCase(t *testing.T) {
	for _, s := range []string{"#5fe3b8", "#5FE3B8", "#5Fe3b8"} {
		c, ok := ParseHex(s)
		if !ok || c != (color.NRGBA{0x5f, 0xe3, 0xb8, 0xff}) {
			t.Errorf("%q gives %v %v, want #5fe3b8", s, c, ok)
		}
	}
}

func TestParseHexRefusesEveryOtherForm(t *testing.T) {
	for _, s := range []string{
		"", "#", "#fff", "#ffffff80", "ffffff", "#gggggg", "red",
		" #ffffff", "#ffffff ", "#fffff\x00", "#+fffff", "#0x1234", "＃ffffff",
	} {
		if c, ok := ParseHex(s); ok {
			t.Errorf("%q was taken as %v", s, c)
		}
	}
}

func TestFormatHexWritesLowerCase(t *testing.T) {
	if got := FormatHex(color.NRGBA{0xAB, 0x0C, 0xFF, 0x10}); got != "#ab0cff" {
		t.Errorf("got %q, want #ab0cff", got)
	}
}

func TestNormalHexGivesOneTextForOneColour(t *testing.T) {
	if s, ok := NormalHex("#AbCdEf"); !ok || s != "#abcdef" {
		t.Errorf("got %q %v, want #abcdef", s, ok)
	}
	if _, ok := NormalHex("#abc"); ok {
		t.Error("a short form was taken")
	}
}
