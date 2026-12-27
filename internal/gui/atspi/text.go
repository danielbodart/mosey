package atspi

// The Text interface. Its offsets count characters (Unicode code
// points), not bytes. Each offset from a call is clamped to the text, so
// no call can read outside it: the text is what the window shows, and an
// obscured field's text is its dots.

// span is one piece of a text: the characters from start up to end.
type span struct{ start, end int }

func (m *Model) textCall(n *node, member string, args []any) (Reply, error) {
	t := []rune(n.text)
	switch member {
	case "GetText":
		start, end := clampRange(len(t), args[0].(int32), args[1].(int32))
		return body(string(t[start:end])), nil
	case "GetCharacterAtOffset":
		off := args[0].(int32)
		if off < 0 || int(off) >= len(t) {
			return body(int32(0)), nil
		}
		return body(int32(t[off])), nil
	case "GetStringAtOffset":
		g := args[1].(uint32)
		if g > GranularityParagraph {
			return Reply{}, refuse(ErrInvalidArgs, "no such granularity")
		}
		s, start, end := stringAt(t, clamp(len(t), args[0].(int32)), g)
		return body(s, start, end), nil
	case "GetTextAtOffset", "GetTextBeforeOffset", "GetTextAfterOffset":
		bt := args[1].(uint32)
		if bt > BoundaryLineEnd {
			return Reply{}, refuse(ErrInvalidArgs, "no such boundary type")
		}
		step := map[string]int{"GetTextBeforeOffset": -1, "GetTextAtOffset": 0, "GetTextAfterOffset": 1}[member]
		s, start, end := textAt(t, clamp(len(t), args[0].(int32)), bt, step)
		return body(s, start, end), nil
	case "GetNSelections":
		return body(int32(0)), nil
	case "GetSelection":
		return body(int32(0), int32(0)), nil
	case "GetAttributes":
		return body(map[string]string{}, int32(0), int32(len(t))), nil
	case "GetAttributeValue":
		return body(""), nil
	case "GetDefaultAttributes", "GetDefaultAttributeSet":
		return body(map[string]string{}), nil
	case "GetCharacterExtents", "GetRangeExtents":
		// moseygui does not give each character's place: the extents of
		// the whole object, in the coordinates asked.
		coord := args[len(args)-1].(uint32)
		e, err := m.extentsIn(n, coord)
		if err != nil {
			return Reply{}, err
		}
		return body(e.X, e.Y, e.W, e.H), nil
	}
	// GetOffsetAtPoint: no character's place is known.
	if args[2].(uint32) > CoordParent {
		return Reply{}, refuse(ErrInvalidArgs, "no such coordinate type")
	}
	return body(int32(-1)), nil
}

// clamp is off held to 0 up to n.
func clamp(n int, off int32) int {
	return max(0, min(int(off), n))
}

// clampRange is the range from start to end in a text of n characters,
// held inside it. An end of -1 is the text's end, as AT-SPI says.
func clampRange(n int, start, end int32) (int, int) {
	s := clamp(n, start)
	e := n
	if end != -1 {
		e = clamp(n, end)
	}
	if e < s {
		e = s
	}
	return s, e
}

// spans cuts t into its pieces of the boundary bt, which run end to end
// over the whole text: characters, words with the spaces after them, or
// lines with their line feed. A sentence is a line: moseygui's texts are
// labels and fields, not prose.
func spans(t []rune, bt uint32) []span {
	var out []span
	switch bt {
	case BoundaryChar:
		for i := range t {
			out = append(out, span{i, i + 1})
		}
	case BoundaryWordStart, BoundaryWordEnd:
		start := 0
		for i := 1; i <= len(t); i++ {
			if i == len(t) || (isSpace(t[i-1]) && !isSpace(t[i])) {
				out = append(out, span{start, i})
				start = i
			}
		}
	default:
		start := 0
		for i := 0; i < len(t); i++ {
			if t[i] == '\n' {
				out = append(out, span{start, i + 1})
				start = i + 1
			}
		}
		if start < len(t) || len(out) == 0 {
			out = append(out, span{start, len(t)})
		}
	}
	return out
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u00a0'
}

// textAt is the piece of t of the boundary bt that holds off (step 0),
// or the one before it (-1) or after it (1), with its start and end. It
// is empty, at off, when there is no such piece.
func textAt(t []rune, off int, bt uint32, step int) (string, int32, int32) {
	list := spans(t, bt)
	at := -1
	for i, s := range list {
		if off >= s.start && off < s.end {
			at = i
			break
		}
	}
	if at == -1 {
		// off is the text's end. A character there is none, but a word
		// or a line there is the last one, which runs to the end.
		at = len(list)
		if bt != BoundaryChar && at > 0 {
			at--
		}
	}
	i := at + step
	if i < 0 || i >= len(list) {
		return "", int32(off), int32(off)
	}
	s := list[i]
	return string(t[s.start:s.end]), int32(s.start), int32(s.end)
}

// stringAt is the piece of t of the granularity g that holds off: a
// character, a word without its spaces, or a line without its line feed.
func stringAt(t []rune, off int, g uint32) (string, int32, int32) {
	bt := BoundaryLineStart
	switch g {
	case GranularityChar:
		bt = BoundaryChar
	case GranularityWord:
		bt = BoundaryWordStart
	}
	s, start, end := textAt(t, off, bt, 0)
	if g == GranularityChar {
		return s, start, end
	}
	r := []rune(s)
	for len(r) > 0 && isSpace(r[len(r)-1]) {
		r = r[:len(r)-1]
		end--
	}
	return string(r), start, end
}
