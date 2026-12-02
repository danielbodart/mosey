package app

import "testing"

func TestMoseySSHOwnSelectsMoseysOwnSSHAndNothingElseDoes(t *testing.T) {
	for _, c := range []struct {
		value string
		build bool
		want  bool
	}{
		{"", false, false},
		{"", true, true},
		{"own", false, true},
		{"own", true, true},
	} {
		got, err := ownSSH(c.build, func(k string) string {
			if k != "MOSEY_SSH" {
				t.Fatalf("read %s", k)
			}
			return c.value
		})
		if err != nil || got != c.want {
			t.Errorf("MOSEY_SSH=%q, build %v: got %v, %v; want %v", c.value, c.build, got, err, c.want)
		}
	}
}

func TestAnUnknownMoseySSHValueIsAnError(t *testing.T) {
	for _, v := range []string{"Own", "go", "own ", "system", "yes"} {
		got, err := ownSSH(true, func(string) string { return v })
		if err == nil || got {
			t.Errorf("MOSEY_SSH=%q: got %v, %v; want an error", v, got, err)
		}
	}
}
