// Unit tests for pure logic in internal/db (no database required).
package db

import "testing"

func TestGenerateSlug(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Rainbow Cycle", "rainbow-cycle"},
		{"  Weird   Slug!! ", "weird-slug"},
		{"ABC123", "abc123"},
		{"---", ""},
		{"multi--dash", "multi-dash"},
		{"_underscores_ok", "_underscores_ok"},
		{"Tab\tand\nnewline", "tab-and-newline"},
		{"leading-dash", "leading-dash"},
		{"trail-dash-", "trail-dash"},
	}
	for _, c := range cases {
		if got := GenerateSlug(c.in); got != c.want {
			t.Errorf("GenerateSlug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		in      NewPresetInput
		wantErr bool
	}{
		{"valid", NewPresetInput{Name: "Ok", Code: "r = 1;"}, false},
		{"empty name", NewPresetInput{Name: "", Code: "r = 1;"}, true},
		{"blank name", NewPresetInput{Name: "   ", Code: "r = 1;"}, true},
		{"empty code", NewPresetInput{Name: "X", Code: ""}, true},
		{"nul in code", NewPresetInput{Name: "X", Code: "r = 1;\x00"}, true},
		{"code too large", NewPresetInput{Name: "X", Code: repeatBytes('a', MaxCodeBytes+1)}, true},
		{"code at cap", NewPresetInput{Name: "X", Code: repeatBytes('a', MaxCodeBytes)}, false},
		{"bad mode", NewPresetInput{Name: "X", Code: "r = 1;", Mode: "warp"}, true},
		{"grid below min", NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: -1}, true},
		{"grid above max", NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: 1025}, true},
		{"grid min ok", NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: MinGridWidth}, false},
		{"grid max ok", NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: MaxGridWidth}, false},
		{"zero grid means default", NewPresetInput{Name: "X", Code: "r = 1;"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Validate(c.in)
			if (err != nil) != c.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, c.wantErr)
			}
			if err != nil && !IsInvalidPreset(err) {
				t.Fatalf("error type %T not *ErrInvalidPreset", err)
			}
			if e, ok := err.(*ErrInvalidPreset); ok && len(e.Details) == 0 {
				t.Fatal("invalid preset error carries no details")
			}
		})
	}
}

func TestWithDefaults(t *testing.T) {
	got := NewPresetInput{Name: "x", Code: "r=1;"}.withDefaults()
	if got.Mode != ModeRepeat || got.GridWidth != 56 {
		t.Errorf("defaults = (%q,%d), want (repeat,56)", got.Mode, got.GridWidth)
	}
	got = NewPresetInput{Mode: ModeShimmy, GridWidth: 19}.withDefaults()
	if got.Mode != ModeShimmy || got.GridWidth != 19 {
		t.Errorf("explicit values overwritten: %+v", got)
	}
}

func TestValidMode(t *testing.T) {
	for _, m := range []Mode{ModeRepeat, ModeScrollLeft, ModeScrollRight, ModeShimmy} {
		if !ValidMode(m) {
			t.Errorf("ValidMode(%q) = false", m)
		}
	}
	for _, m := range []Mode{"", "composed", "REPEAT", "scroll"} {
		if ValidMode(m) {
			t.Errorf("ValidMode(%q) = true", m)
		}
	}
}

func TestVersionOf(t *testing.T) {
	cases := []struct {
		in   string
		want int
		bad  bool
	}{
		{"0001_init.sql", 1, false},
		{"0042_fancy_name.sql", 42, false},
		{"migrations/0007_x.sql", 7, false},
		{"nope.sql", 0, true},
		{"xx_bad.sql", 0, true},
	}
	for _, c := range cases {
		got, err := versionOf(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("versionOf(%q) expected error, got %d", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("versionOf(%q) = %d, %v; want %d", c.in, got, err, c.want)
		}
	}
}

func repeatBytes(b byte, n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return string(out)
}
