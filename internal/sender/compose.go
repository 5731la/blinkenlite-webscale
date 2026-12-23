package sender

import (
	"fmt"
	"strconv"
	"strings"
)

// formatSpeed renders a speed multiplier as an anarchy numeric literal.
// strconv.FormatFloat with 'f' and -1 precision gives the shortest exact
// representation ("8" for 8.0, "0.5" for 0.5) which anarchy's parser accepts.
func formatSpeed(speed float64) string {
	return strconv.FormatFloat(speed, 'f', -1, 64)
}

// ComposeProgram wraps a user pattern into a standalone anarchy program that
// drives the flat LED index. The prologue maps the CLI-provided runtime
// variable `x` (flat pixel index 0..1031) onto (row, col) coordinates of a
// W-column virtual grid, applies the mode-dependent horizontal transform, and
// overwrites `x`/`y` in place so the pattern body reads mapped coordinates
// unchanged. All math uses only operators present in anarchy.pest:
//
//	+ - * / % ** & | ^ << >> == != < > <= >= && || !
//	functions: sin cos tan asin acos atan abs sqrt log len
//
// Integer floor division is expressed as `(a / b) & 4294967295`: the bitwise-AND
// operator casts f32→u32 in this language, and the cast SATURATES at u32::MAX
// rather than wrapping (probe-verified against anarchy_core: -1.0 & 4294967295
// → 0.0; 1031.5 → 1031). Non-negative quotients — guaranteed by every mode
// expression and the CLI's x ∈ [0,1032) domain — therefore truncate exactly
// like floor(). Negative intermediates would clamp to 0, a second reason the
// mode table keeps operands non-negative. compose_test.go pins these facts.
//
// Grammar constraint: program = SOI ~ function_definitions ~ statement_block ~
// EOI. All function definitions MUST precede all statements. Since the prologue
// is statements, leading function definitions in the pattern are extracted and
// re-emitted BEFORE the prologue; the remainder follows it verbatim.
//
// This function is the SINGLE SOURCE OF TRUTH shared with the frontend via the
// contract test in internal/sender/compose_test.go (TestComposeOutputShape pins
// the exact TIME/OFF/SHIM formulas); keep it pure and deterministic (no randomness,
// no time-of-day).
func ComposeProgram(patternCode string, mode Mode, gridWidth int, speed float64) string {
	if gridWidth < MinGridWidth || gridWidth > MaxGridWidth {
		// Caller validated already; defensive fallback keeps output well-formed.
		gridWidth = 56
	}
	W := fmt.Sprintf("%d", gridWidth)

	var transformX string
	switch mode {
	case ModeRepeat:
		transformX = "COL"
	case ModeScrollLeft:
		transformX = "(COL + OFF) % " + W
	case ModeScrollRight:
		transformX = "(COL + " + W + " - OFF) % " + W
	case ModeShimmy:
		transformX = "COL - SHIM"
	default:
		// ModeComposed or unknown: pass pattern through untouched.
		return patternCode
	}

	funcBlock, bodyBlock := splitLeadingFunctions(patternCode)

	var b strings.Builder
	b.WriteString("// Composed by blinkenlite-webscale\n")
	fmt.Fprintf(&b, "// mode: %s | width: %d | speed: %g\n", mode, gridWidth, speed)
	// Function definitions must precede all statements; hoist them above the
	// prologue so composed output parses regardless of where the pattern put
	// its helpers. Bodies are unaffected: definitions only bind names, and any
	// call sites execute later in the body block.
	if funcBlock != "" {
		b.WriteString(funcBlock)
		if !strings.HasSuffix(funcBlock, "\n") {
			b.WriteByte('\n')
		}
	}
	// Prologue operates on the CLI-provided runtime var `x` (flat LED index).
	// The CLI supplies `time` as milliseconds scaled by 1000*t/27. We fold
	// TSCALE into TIME first so a single slider governs perceived speed in ALL
	// modes, then derive every phase from TIME. One full cycle of the pattern's
	// motion = 27 time-units: SPEED=1 → ~37 s per sweep at the device's 30 Hz;
	// SPEED=8 → ~4.6 s. Values below 1 give slow, ambient movement.
	b.WriteString("ROW  = (x / ")
	b.WriteString(W)
	b.WriteString(") & 4294967295;\n") // integer row via saturating-cast floor
	b.WriteString("COL  = x - ROW * ")
	b.WriteString(W)
	b.WriteString(";\n") // column within row
	b.WriteString("TIME = (time * ")
	b.WriteString(formatSpeed(speed))
	b.WriteString(") / 27.0;\n")
	fmt.Fprintf(&b, "OFF  = (TIME %% %s);\n", W)
	// Triangle wave 0..W from one assignment per line (anarchy has no let):
	// SHIM_RAW in [0,2W); abs(SHIM_RAW - W) is the triangle wave peaking at W.
	fmt.Fprintf(&b, "SHIM_RAW = (TIME %% (%s * 2));\n", W)
	b.WriteString("SHIM = abs(SHIM_RAW - ")
	b.WriteString(W)
	b.WriteString(");\n")
	b.WriteString("x = ")
	b.WriteString(transformX)
	b.WriteString(";\n")
	b.WriteString("y = ROW;\n")
	// Pattern body: verbatim remainder. It reads x,y,time,random and writes r,g,b.
	b.WriteString(bodyBlock)
	if !strings.HasSuffix(bodyBlock, "\n") {
		b.WriteByte('\n')
	}
	return b.String()
}

// splitLeadingFunctions separates the leading function-definition section of an
// anarchy source (definitions plus interleaved blank lines and comments, with
// brace-depth tracking for multi-line bodies) from the remaining source.
// Returns ("", src) when the source has no leading function definitions, leaving
// it untouched. Unbalanced braces also abort the split rather than guess.
func splitLeadingFunctions(src string) (string, string) {
	// Only attempt hoisting if the source (ignoring leading blanks/comments)
	// actually begins with a function definition. A lone statement like "r=x;"
	// must pass through untouched.
	lines := strings.Split(src, "\n")
	firstNonBlank := -1
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t != "" && !strings.HasPrefix(t, "//") {
			firstNonBlank = i
			break
		}
	}
	if firstNonBlank < 0 || !strings.HasPrefix(strings.TrimSpace(lines[firstNonBlank]), "function ") {
		return "", src // no leading function defs; leave source alone
	}
	idx := firstNonBlank
	lastDefEnd := -1 // index just past the last completed definition line
	for idx < len(lines) {
		t := strings.TrimSpace(lines[idx])
		if t == "" || strings.HasPrefix(t, "//") {
			// Blank/comment between definitions: skip, stay in hoist mode.
			idx++
			continue
		}
		if strings.HasPrefix(t, "function ") {
			// Consume this definition; may span multiple lines via braces.
			depth := 0
			for idx < len(lines) {
				depth += braceDelta(lines[idx])
				idx++
				if depth <= 0 {
					break
				}
			}
			if depth > 0 {
				return "", src // unclosed brace in definition; refuse to guess boundary
			}
			lastDefEnd = idx
			continue
		}
		// First statement: stop hoisting.
		break
	}
	if lastDefEnd < 0 {
		return "", src
	}
	// Extend across trailing blanks/comments belonging to the definition section.
	end := lastDefEnd
	for end < len(lines) {
		t := strings.TrimSpace(lines[end])
		if t != "" && !strings.HasPrefix(t, "//") {
			break
		}
		end++
	}
	return strings.Join(lines[firstNonBlank:end], "\n"), strings.Join(lines[end:], "\n")
}

// braceDelta counts net '{' minus '}' occurrences in a line. Anarchy has no
// string literals, so brace characters only carry structural meaning.
func braceDelta(line string) int {
	d := 0
	for i := range line {
		switch line[i] {
		case '{':
			d++
		case '}':
			d--
		}
	}
	return d
}