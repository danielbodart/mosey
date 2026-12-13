package theme

import "image/color"

// The map from each component and variant of catalog v1 to the tokens of
// the theme (ui.md §7.2). A surface names only a variant (§7), so these
// two functions are all that a surface can choose of its look.

// Text is the size and weight of the Text variant v: "body", "caption"
// or "title". Any other variant reads as "body", the default (ui.md §7,
// versioning.md §8.2 rule 5).
func (t *Theme) Text(v string) TextStyle {
	switch v {
	case "caption":
		return t.Caption
	case "title":
		return t.Title
	}
	return t.Body
}

// ButtonStyle is the look of a Button: its fill, with A = 0 for none,
// and the colour of the text in it.
type ButtonStyle struct {
	Fill, Content color.NRGBA
}

// Button is the look of the Button variant v: "default", "primary" or
// "borderless". Any other variant reads as "default".
func (t *Theme) Button(v string) ButtonStyle {
	switch v {
	case "primary":
		return ButtonStyle{Fill: t.Primary, Content: t.OnPrimary}
	case "borderless":
		return ButtonStyle{Content: t.OnSurface}
	}
	return ButtonStyle{Fill: t.SecondaryContainer, Content: t.OnSecondaryContainer}
}
