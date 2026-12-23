// Contract tests: composer output must be deterministic, preserve the pattern
// body, and (with TEST_COMPOSER_CORE=1) execute under the real anarchy_core via
// a prebuilt harness binary whose path comes from COMPOSER_HARNESS.
package sender

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func TestComposeOutputShape(t *testing.T) {
	pattern := "r = (x * 255 / 56);\ng = (y * 255 / 19);\nb = (time % 255);"
	modes := []Mode{ModeRepeat, ModeScrollLeft, ModeScrollRight, ModeShimmy}
	for _, mode := range modes {
		out := ComposeProgram(pattern, mode, 56, 8.0)
		if !strings.Contains(out, "ROW  = (x / 56) & 4294967295;") {
			t.Errorf("mode %s: missing floor-division prologue", mode)
		}
		if strings.Contains(out, " X ") || strings.HasPrefix(out, "X ") {
			t.Errorf("mode %s: prologue references undefined uppercase X", mode)
		}
		if !strings.HasSuffix(strings.TrimRight(out, "\n"), strings.TrimRight(pattern, "\n")) {
			t.Errorf("mode %s: pattern body not preserved verbatim at end", mode)
		}
		if !strings.Contains(out, "TIME = (time * 8) / 27.0;") {
			t.Errorf("mode %s: missing TIME variable extraction", mode)
		}
		if !strings.Contains(out, "OFF  = (TIME % 56);") {
			t.Errorf("mode %s: missing OFF formula pinning TIME %% W", mode)
		}
		if !strings.Contains(out, "SHIM_RAW = (TIME % (56 * 2));") {
			t.Errorf("mode %s: missing SHIM_RAW formula", mode)
		}
		if !strings.Contains(out, "SHIM = abs(SHIM_RAW - 56);") && mode == ModeShimmy {
			t.Errorf("mode %s: shim triangle wave missing", mode)
		}
	}
	if got := ComposeProgram("r=1;", ModeComposed, 56, 1); got != "r=1;" {
		t.Errorf("ModeComposed should pass through unchanged, got %q", got)
	}
}

func TestComposeDeterminism(t *testing.T) {
	p := "r=x;"
	if ComposeProgram(p, ModeScrollLeft, 56, 8) != ComposeProgram(p, ModeScrollLeft, 56, 8) {
		t.Error("ComposeProgram is not deterministic")
	}
}

func TestComposerAgainstRealCore(t *testing.T) {
	if os.Getenv("TEST_COMPOSER_CORE") == "" {
		t.Skip("set TEST_COMPOSER_CORE=1 and COMPOSER_HARNESS=<path> to run against vendored anarchy_core")
	}
	harness := os.Getenv("COMPOSER_HARNESS")
	if harness == "" {
		t.Fatal("COMPOSER_HARNESS env var required when TEST_COMPOSER_CORE=1")
	}
	cases := []struct {
		name string
		code string
		x    float64
		want float64
	}{
		{"floor_100_56", "result = x / 56; result = result & 4294967295;", 100, 1},
		{"floor_55_56", "result = x / 56; result = result & 4294967295;", 55.9, 0},
		{"floor_1031_56", "result = x / 56; result = result & 4294967295;", 1031, 18},
		{"col_mod", "row = (x / 56) & 4294967295; result = x - row * 56;", 100, 44},
		{"neg_clamps_to_zero", "result = x / 56; result = result & 4294967295;", -1, 0},
		{"shim_peak", "result = abs(((0 * 8) % 27) % (56 * 2) - 56);", 0, 56},
		{"shim_mid", "result = abs(((56 * 27) % 27) % (56 * 2) - 56);", 0, 56},
		{"composed_repeat_x_passes_through", "ROW = (x / 56) & 4294967295;\nCOL = x - ROW * 56;\nx = COL;\ny = ROW;\nresult = x;", 100, 44},
	}
	for _, c := range cases {
		cmd := exec.Command(harness, "--expr", c.code, "--x", strconv.FormatFloat(c.x, 'f', -1, 64))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: harness error: %v", c.name, err)
		}
		got, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		if err != nil {
			t.Fatalf("%s: harness output %q not numeric: %v", c.name, out, err)
		}
		if diff := got - c.want; diff > 0.001 || diff < -0.001 {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
func TestComposeHoistsFunctionDefsBeforePrologue(t *testing.T) {
	pattern := "// comment\nfunction flr(v) { f = v % 1.0; return v - f; }\n\nfunction mx(a, b) { if (a > b) { return a; } return b; }\nr = flr(mx(x, 1));\ng = 0.0;\nb = 0.0;\n"
	for _, mode := range []Mode{ModeRepeat, ModeScrollLeft, ModeScrollRight, ModeShimmy} {
		out := ComposeProgram(pattern, mode, 56, 1.0)
		funcIdx := strings.Index(out, "function flr")
		prologueIdx := strings.Index(out, "ROW  = (x / 56)")
		bodyIdx := strings.Index(out, "r = flr(mx(x, 1));")
		if funcIdx < 0 || prologueIdx < 0 || bodyIdx < 0 {
			t.Fatalf("mode %s: missing sections in output:\n%s", mode, out)
		}
		if !(funcIdx < prologueIdx && prologueIdx < bodyIdx) {
			t.Errorf("mode %s: expected func defs before prologue before body, got idx %d/%d/%d", mode, funcIdx, prologueIdx, bodyIdx)
		}
	}
}

func TestSplitLeadingFunctions_NoDefs(t *testing.T) {
	src := "r = x;\ng = y;\n"
	f, r := splitLeadingFunctions(src)
	if f != "" || r != src {
		t.Errorf("no-defs case: got (%q, %q), want (\"\", %q)", f, r, src)
	}
}

func TestSplitLeadingFunctions_CommentsAndBlanksPreservedInFuncBlock(t *testing.T) {
	src := "// header comment\nfunction f() { return 1; }\n\n// between\nr = f();\n"
	f, r := splitLeadingFunctions(src)
	if !strings.Contains(f, "function f()") || !strings.Contains(f, "// between") {
		t.Errorf("func block should include trailing comment: %q", f)
	}
	if !strings.HasPrefix(strings.TrimSpace(r), "r = f();") {
		t.Errorf("remainder should start at first statement: %q", r)
	}
}

func TestSplitLeadingFunctions_MultilineBody(t *testing.T) {
	src := "function f() {\n  if (x > 0) {\n    return 1;\n  }\n  return 0;\n}\nr = f();\n"
	f, r := splitLeadingFunctions(src)
	if !strings.Contains(f, "return 0;") || !strings.HasSuffix(strings.TrimSpace(f), "}") {
		t.Errorf("multi-line body not captured whole: %q", f)
	}
	if !strings.HasPrefix(strings.TrimSpace(r), "r = f();") {
		t.Errorf("remainder wrong: %q", r)
	}
}

func TestSplitLeadingFunctions_UnbalancedBracesRefusesSplit(t *testing.T) {
	src := "function f() {\nif (x) {\n"
	f, r := splitLeadingFunctions(src)
	if f != "" || r != src {
		t.Errorf("unbalanced braces should pass through unchanged, got (%q, %q)", f, r)
	}
}
