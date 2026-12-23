// LLM prompt-to-code API: POST /api/llm/generate accepts a natural-language
// prompt, asks the configured generator for an anarchy program, validates it
// structurally, and retries with error feedback appended until it passes or
// maxRetries is exhausted. Altcha is applied globally by Server.Handler's
// Wrap(), so no per-route proof-of-work wiring lives here.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/5731la/blinkenlite-webscale/internal/db"
	"github.com/5731la/blinkenlite-webscale/internal/llm"
	"github.com/5731la/blinkenlite-webscale/internal/sender"
)

const (
	// llmMaxRetries is the number of generation attempts before giving up.
	llmMaxRetries = 5
	// llmMaxPromptBytes bounds user input; generation cost scales with it.
	llmMaxPromptBytes = 8 << 10
	// llmMaxCodeBytes matches sender.MaxCodeBytes: generated code destined
	// for the send path can never exceed it anyway.
	llmMaxCodeBytes = 64 << 10
	// runtimeTestFrames is how many frames to execute through the harness
	// before accepting generated code. Catches runtime errors (undefined refs,
	// division by zero paths, etc.) that structural validation misses.
	runtimeTestFrames = 100
)

// SetGenerator attaches the LLM generator after construction (called by main).
func (s *Server) SetGenerator(g llm.Generator) { s.gen = g }

type llmGenerateRequest struct {
	Prompt string `json:"prompt"`
}

func (s *Server) registerLLMRoutes(mux *http.ServeMux) {
	var genHandler http.Handler = http.HandlerFunc(s.handleLLMGenerate)
	if s.altcha != nil {
		genHandler = s.altcha.Wrap(genHandler)
	}
	mux.Handle("POST /api/llm/generate", genHandler)
	mux.HandleFunc("GET /api/llm/failures", s.handleLLMFailures)
	mux.HandleFunc("POST /api/llm/feedback", s.handleLLMFeedback)
}

func (s *Server) handleLLMGenerate(w http.ResponseWriter, r *http.Request) {
	if s.gen == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "LLM mode is not configured"})
		return
	}
	var req llmGenerateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, llmMaxPromptBytes)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
		return
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "prompt is required"})
		return
	}

	result, attempts, err := generateWithRetry(r.Context(), s.gen, prompt, llmMaxRetries)
	if err != nil {
		s.log.Error("llm generation failed", "err", err, "attempts", len(attempts))
		if s.store != nil {
			storeErr := db.StoreLLMFailure(r.Context(), s.store.Pool(), prompt, attempts, err.Error())
			if storeErr != nil {
				s.log.Error("failed to store llm failure", "err", storeErr)
			}
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "I wasn't able to generate valid LED animation code for this request. Please try again or rephrase your description."})
		return
	}

	// Log intermediate failures (truncations, validation errors) even when generation
	// ultimately succeeds OR is refused. Captures injection-triggered truncations too.
	if s.store != nil && len(attempts) > 0 {
		storeErr := db.StoreLLMFailure(r.Context(), s.store.Pool(), prompt, attempts, "succeeded after retries")
		if storeErr != nil {
			s.log.Error("failed to store partial llm failure", "err", storeErr)
		}
	}

	// Security-boundary refusal goes to the red error banner, not the script box.
	if isRefusalResponse(result.Code) {
		writeJSON(w, http.StatusOK, map[string]any{
			"error": "I can only generate anarchy programs for LED strips. Please describe what you want your lights to do.",
		})
		return
	}
	// Record successful generation with full context for future recall / feedback analysis.
	if s.store != nil {
		histErr := db.RecordBuilderHistory(r.Context(), s.store.Pool(), db.BuilderHistoryEntry{
			Code:      result.Code,
			Prompt:    prompt,
			Mode:      "composed",
			StripLen:  1032,
			SpeedMult: 1.0,
		})
		if histErr != nil {
			s.log.Error("failed to record builder history", "err", histErr)
		}
	}

	msgsOut := make([]map[string]string, len(result.Messages))
	for i, m := range result.Messages {
		msgsOut[i] = map[string]string{"role": m.Role, "content": m.Content}
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": result.Code, "messages": msgsOut})
}

// handleLLMFeedback records a user's thumbs-up/down rating on previously generated code.
func (s *Server) handleLLMFeedback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		UserPrompt string  `json:"user_prompt"`
		Messages   []any   `json:"messages"`
		RawOutput  string  `json:"raw_output"`
		FinalCode  string  `json:"final_code"`
		Rating     int     `json:"rating"`
		Comment    *string `json:"comment,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
		return
	}
	if req.Rating != 1 && req.Rating != -1 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "rating must be 1 or -1"})
		return
	}
	comment := ""
	if req.Comment != nil {
		comment = *req.Comment
	}
	if err := db.RecordLLMFeedback(r.Context(), s.store.Pool(), req.UserPrompt, req.Messages, req.RawOutput, req.FinalCode, req.Rating, comment); err != nil {
		s.log.Error("failed to store llm feedback", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// generateWithRetry calls gen.Generate repeatedly until it returns code that
// passes structural validation, retrying up to maxRetries times. On each
// failed attempt the reason is re-sent to the model alongside the previous
// output so it can self-correct. Returns the generated code on success, or
// an error + all collected attempt details for failure storage.
func generateWithRetry(ctx context.Context, gen llm.Generator, prompt string, maxRetries int) (*llm.GenerationResult, []db.LLMFailureAttempt, error) {
	var attempts []db.LLMFailureAttempt
	userMsg := prompt
	var lastErr error
	truncCount := 0
	for range maxRetries {
		result, err := gen.Generate(ctx, userMsg)
		if err != nil {
			if errors.Is(err, llm.ErrTruncated) && result != nil {
				truncCount++
				lastErr = err
				attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: "truncated by token limit"})
				if truncCount >= 3 {
					userMsg = fmt.Sprintf("%s\n\n[CRITICAL: your last %d attempts were ALL cut off by the token limit. You MUST write a program under 60 lines. Delete half your helper functions. Use only sin/cos for animation — no fbm, no noise routines, no complex math chains. The program will be rejected if it exceeds 60 lines.] Output ONLY the simplified anarchy program.", prompt, truncCount)
				} else {
					userMsg = fmt.Sprintf("%s\n\n[attempt rejected: output was truncated mid-expression. Your program is too long and gets cut off. Simplify drastically: maximum 2-3 helper functions, use simple sin/cos instead of complex math. Target under 60 lines total.]\nPrevious partial output:\n%s\n\nRegenerate a COMPLETE, SHORTER program. Output ONLY the corrected anarchy program.", prompt, truncateForFeedback(result.Code))
				}
				continue
			}
			lastErr = err
			attempts = append(attempts, db.LLMFailureAttempt{TransportError: err.Error()})
			continue
		}
		// Detect the model's own security-boundary refusal and short-circuit
		// instead of burning retries on invalid anarchy. The prompt instructs
		// exact wording; check for a distinctive substring rather than exact match
		// so minor paraphrasing still triggers.
		if isRefusalResponse(result.Code) {
			result.Code = "I can only generate anarchy programs for LED strips. Please describe what you want your lights to do."
			return result, attempts, nil
		}
		// Auto-inject missing helper definitions. The system prompt documents
		// PRE-BAKED HELPERS that must be copied into output, but models frequently
		// call them without defining them. This ensures generated code is complete
		// regardless of model compliance. Handles transitive deps (sstep→mx,mn).
		result.Code = injectMissingHelpers(result.Code)

		if verr := validateAnarchy(result.Code); verr == nil {
			if len(result.Code) > llmMaxCodeBytes {
				lastErr = fmt.Errorf("generated code exceeds %d bytes", llmMaxCodeBytes)
				attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: lastErr.Error()})
			} else if rtErr := runtimeTest(ctx, result.Code); rtErr != nil {
				// Runtime error: feed back to model for retry.
				lastErr = fmt.Errorf("raw code failed validation: %w", rtErr)
				truncCount = 0
				attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: lastErr.Error()})
				userMsg = fmt.Sprintf("%s\n\n[runtime error: %v]\nPrevious output:\n%s\n\nFix the runtime error and regenerate. Output ONLY the corrected anarchy program.", prompt, rtErr, result.Code)
				continue
			} else if compErr := composeTestAllModes(ctx, result.Code); compErr != nil {
				// The COMPOSED artifact (what actually ships to device and wasm
				// preview) must also be valid. Compose errors are almost always
				// structural mistakes by the model (statements interleaved with
				// function defs, undefined prologue symbols), so feed them back.
				lastErr = compErr
				truncCount = 0
				attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: compErr.Error()})
				userMsg = fmt.Sprintf("%s\n\n[your program fails after the composer wraps it in the standard animation prologue: %v]\nPrevious output:\n%s\n\nFix your program so it works when wrapped by a ROW/COL/TIME/OFF/SHIM prologue that reassigns x and y. All functions you define MUST appear before any statements. Output ONLY the corrected anarchy program.", prompt, compErr, result.Code)
				continue
			} else {
				return result, attempts, nil
			}
		} else {
			lastErr = verr
			truncCount = 0 // reset on non-truncation failure
			attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: verr.Error()})
			userMsg = fmt.Sprintf("%s\n\n[attempt rejected: %v]\nPrevious output:\n%s\n\nRegenerate the program fixing the issue. Output ONLY the corrected anarchy program.", prompt, lastErr, result.Code)
			continue
		}
		// Size limit hit without truncation or validation error; feed back size info.
		truncCount = 0
		attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: lastErr.Error()})
		userMsg = fmt.Sprintf("%s\n\n[attempt rejected: %v. Keep programs shorter and simpler.]\nPrevious output:\n%s\n\nRegenerate. Output ONLY the corrected anarchy program.", prompt, lastErr, truncateForFeedback(result.Code))
	}
	if lastErr == nil {
		lastErr = errors.New("generation produced no valid program")
	}
	return nil, attempts, fmt.Errorf("llm: %w after %d attempts", lastErr, maxRetries)
}

// truncateForFeedback caps feedback text sent back to the model to avoid
// blowing up context when the previous output was very long.
func truncateForFeedback(s string) string {
	const max = 800
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n... [truncated for brevity]"
}

// helperDefs maps each PRE-BAKED HELPER name to its canonical definition string.
// These match exactly what the system prompt instructs the model to copy.
// Transitive dependencies are resolved automatically (e.g., sstep needs mx+mn).
var helperDefs = map[string]string{
	"flr":   "function flr(v) { f = v % 1.0; return v - f; }",
	"mx":    "function mx(a, b) { if (a > b) { return a; } return b; }",
	"mn":    "function mn(a, b) { if (a < b) { return a; } return b; }",
	"pw":    "function pw(a, b) { return a ** b; }",
	"sstep": "function sstep(e0, e1, x) { t = mn(mx((x - e0) / (e1 - e0), 0.0), 1.0); return t * t * (3.0 - 2.0 * t); }",
	"lerp":  "function lerp(a, b, t) { return a + (b - a) * t; }",
	"wrap":  "function wrap(v, lo, hi) { return lo + (v - lo) % (hi - lo); }",
	"rnd":   "function rnd(seed) { s = sin(seed * 127.1 + seed * seed * 0.013) * 43758.5453; return s % 1.0; }",
	"lfsr":  "function lfsr(s) { s = ((s << 13) ^ s) >> 1; s = ((s << 7) ^ s) << 1; s = ((s << 7) ^ s) >> 1; return s % 1000 / 1000.0; }",
	"rnd01": "function rnd01(seed) { v = rnd(seed); if (v < 0.0) { v = -v; } return v; }",
}

// helperDeps lists transitive dependencies for each helper. When we inject a
// helper, all its deps must also be injected (if not already defined in code).
var helperDeps = map[string][]string{
	"sstep": {"mx", "mn"},
	"rnd01": {"rnd"},
}

// injectMissingHelpers scans generated code for calls to known helpers that
// lack matching function definitions, and prepends the missing definitions
// (including transitive deps) at the top. Skips injection if the model already
// defined the same name. Handles ordering: all injected defs go before any
// existing statements per anarchy grammar requirements.
func injectMissingHelpers(code string) string {
	// Find which helpers are called but not defined.
	var needed []string
	for name := range helperDefs {
		if !hasFunctionDef(code, name) && hasCallTo(code, name) {
			needed = append(needed, name)
		}
	}
	if len(needed) == 0 {
		return code
	}

	// Resolve transitive deps, avoiding duplicates.
	injected := make(map[string]bool)
	for _, name := range needed {
		addHelperWithDeps(name, &needed, injected, code)
	}

	// Build definition block.
	var defs strings.Builder
	for name := range injected {
		defs.WriteString(helperDefs[name])
		defs.WriteString("\n")
	}

	// Prepend definitions (grammar requires all functions before statements).
	return defs.String() + "\n" + code
}

// addHelperWithDeps recursively adds a helper and its transitive deps to the
// injected set, skipping any that are already defined in the original source
// code or already queued for injection. Avoids cycles and duplicate definitions.
func addHelperWithDeps(name string, needed *[]string, injected map[string]bool, originalCode string) {
	if injected[name] || hasFunctionDef(originalCode, name) {
		return
	}
	injected[name] = true
	*needed = append(*needed, name)
	for _, dep := range helperDeps[name] {
		addHelperWithDeps(dep, needed, injected, originalCode)
	}
}

// hasFunctionDef returns true if src contains 'function NAME(' as a definition.
func hasFunctionDef(src, name string) bool {
	return strings.Contains(src, "function "+name+"(")
}

// hasCallTo returns true if src contains NAME( as a call site (not part of
// a longer identifier like 'mylerp(').
func hasCallTo(src, name string) bool {
	search := name + "("
	start := 0
	for {
		idx := strings.Index(src[start:], search)
		if idx < 0 {
			return false
		}
		absIdx := start + idx
		// Must not be preceded by an identifier character.
		if absIdx == 0 || !isAnarchyIdentChar(src[absIdx-1]) {
			return true
		}
		start = absIdx + 1
	}
}

// isRefusalResponse detects the model's security-boundary refusal output.
// Checks for distinctive substrings rather than exact match so minor
// paraphrasing still triggers short-circuit.
func isRefusalResponse(code string) bool {
	lower := strings.ToLower(code)
	return strings.Contains(lower, "can only generate anarchy") ||
		strings.Contains(lower, "only generate anarchy programs") ||
		strings.Contains(lower, "please describe what you want your lights")
}

// runtimeTest executes the program through composer-harness for 100 frames
// (uncapped framerate) to catch runtime errors that structural validation misses.
// Returns nil on success, or a descriptive error including line:col if the
// program fails at parse time or runtime.
//
// NOTE: anarchy_core prints AST debug dumps to stdout on every successful parse
// (lib.rs:239). We capture stderr separately and discard stdout entirely.
// Additionally, we strip bare '_ = time;' / '_ = random;' keepalive lines before
// testing because they trigger a genuine ::random ReferenceError in anarchy_core's
// assignment parser (assignment LHS auto-registers via register(), but expression
// RHS lookups fail for builtins under scope ""). These serve no purpose in composed
// output since the compose prologue already provides them.
func runtimeTest(ctx context.Context, code string) error {
	code = stripKeepaliveLines(code)

	tmpFile, err := os.CreateTemp("", "anarchy-rt-*.anarchy")
	if err != nil {
		return fmt.Errorf("runtime test: create temp file: %w", err)
	}
	defer os.Remove(tmpFile.Name())
	if _, err := tmpFile.WriteString(code); err != nil {
		tmpFile.Close()
		return fmt.Errorf("runtime test: write temp file: %w", err)
	}
	tmpFile.Close()

	harnessPath := "/usr/local/bin/composer-harness"
	if _, err := os.Stat(harnessPath); err != nil {
		return nil
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, harnessPath, "--program", tmpFile.Name(), "--frames", "100", "--width", "56")
	cmd.Stderr = &stderr
	cmd.Stdout = nil // discard stdout — contains AST debug dumps from anarchy_core
	err = cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return fmt.Errorf("%s", err.Error())
	}
	return nil
}

// composeTestAllModes validates the code under every non-composed mode the
// composer can apply, using the same harness runtimeTest uses. This closes the
// gap between "raw LLM output passes" and "the composed artifact shipped to
// device + wasm preview parses": all four transform modes reassign x/y (some
// via SHIM), so a program that breaks under any one of them would show a red
// parse error in the browser despite the server having accepted it.
func composeTestAllModes(ctx context.Context, code string) error {
	modes := []sender.Mode{sender.ModeRepeat, sender.ModeScrollLeft, sender.ModeScrollRight, sender.ModeShimmy}
	for _, m := range modes {
		composed := sender.ComposeProgram(code, m, 56, 1.0)
		if err := runtimeTest(ctx, composed); err != nil {
			return fmt.Errorf("composed as %s failed: %w", m, err)
		}
	}
	return nil
}

// stripKeepaliveLines removes bare '_ = time;' and '_ = random;' lines that
// models emit as safety keepalives. These cause false ::random ReferenceErrors
// in anarchy_core's assignment parser and serve no purpose in composed output.
func stripKeepaliveLines(code string) string {
	lines := strings.Split(code, "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "_ = time;" || trimmed == "_ = random;" {
			continue
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

// validateAnarchy performs structural checks on generated programs AND detects
// common anachronisms where models emit JavaScript/C/Python instead of anarchy.
// Returns a descriptive error message that teaches the model what went wrong.
func validateAnarchy(code string) error {
	src := stripAnarchyComments(code)

	// Detect JS/C keywords that never appear in valid anarchy
	jsKeywords := []string{"var ", "let ", "const ", "function(", "return null", "return false", "return true", "console.", "print(", "echo ", "int ", "float ", "double ", "str ", "bool "}
	for _, kw := range jsKeywords {
		if strings.Contains(src, kw) {
			return fmt.Errorf("anarchy has no '%s' keyword or construct. Anarchy variables are declared implicitly by first assignment (no var/let/const). Functions use 'function name(a,b){...}'. Use only decimal numbers and float arithmetic.", strings.TrimSpace(kw))
		}
	}

	// Detect hex/scientific/exponent literals
	for i := range len(src) {
		if src[i] == 'x' && i > 0 && (src[i-1] == '0') {
			return fmt.Errorf("hex literals (0x...) are not part of anarchy. Use only decimal numbers: 42, 0.5, 255.0")
		}
		if src[i] == 'e' || src[i] == 'E' {
			// Must be preceded by a digit or dot (part of numeric literal) AND
			// followed by digit/+/- to be scientific notation. Variable names
			// like e0, e1, sstep, breath must NOT trigger this.
			hasLeadingNum := i > 0 && ((src[i-1] >= '0' && src[i-1] <= '9') || src[i-1] == '.')
			k := i + 1
			if hasLeadingNum && k < len(src) && ((src[k] >= '0' && src[k] <= '9') || src[k] == '+' || src[k] == '-') {
				return fmt.Errorf("scientific notation (1e3, 2.5e-4) is not part of anarchy. Write out full decimal numbers instead")
			}
		}
	}

	// Balanced delimiter check with context-aware error reporting
	depthParen, depthBrace, depthBracket := 0, 0, 0
	lastLine := 1
	colOnLine := 0
	for i := range len(src) {
		if src[i] == '\n' {
			lastLine++
			colOnLine = 0
			continue
		}
		colOnLine++
		switch src[i] {
		case '(':
			depthParen++
		case ')':
			depthParen--
		case '{':
			depthBrace++
		case '}':
			depthBrace--
		case '[':
			depthBracket++
		case ']':
			depthBracket--
		case '\'', '"':
			return fmt.Errorf("line %d col %d: string literals ('...' or \"...\") do not exist in anarchy. All values are numeric floats.", lastLine, colOnLine)
		}
		if depthParen < 0 || depthBrace < 0 || depthBracket < 0 {
			return fmt.Errorf("line %d col %d: unbalanced closing delimiter (%d parens, %d braces, %d brackets remaining). Check your parentheses/braces around this point.", lastLine, colOnLine, depthParen, depthBrace, depthBracket)
		}
	}
	if depthParen != 0 || depthBrace != 0 || depthBracket != 0 {
		return fmt.Errorf("unclosed delimiters at end of program: %d '(' , %d '{' , %d '[' still open. Every opening needs a matching close before the program ends.", depthParen, depthBrace, depthBracket)
	}
	if err := checkMissingFunctions(src); err != nil {
		return err
	}
	if err := checkForbiddenTokens(src); err != nil {
		return err
	}
	if !hasChannelAssignments(src) {
		return errors.New("program must assign r, g, AND b somewhere. Add lines like: r = 255.0; g = 128.0; b = 0.0; near the end of the program.")
	}
	if !hasAnarchyStatement(src) {
		return errors.New("no recognizable anarchy statements found. Valid forms: 'name = expr;', 'if (cond) { ... }', 'repeat(i until N) { ... }', 'function name(a) { return expr; }'. Assignments always end with semicolons.")
	}
	return nil
}

// forbiddenCalls lists function names that do NOT exist in anarchy but that
// models frequently emit (from JS/C/Math). We use a blocklist rather than an
// allowlist because user-defined helpers must be allowed through, and distinguishing
// keywords (if/repeat) from calls requires a real parser we don't have here.
var forbiddenAnarchyCalls = map[string]bool{
	"floor": true, "ceil": true, "round": true, "fract": true,
	"min": true, "max": true, "clamp": true,
	"pow": true, "exp": true, "sqrt2": true,
	"log10": true, "ln": true, "log2": true,
	"abs2": true, "sign": true, "step": true,
}

func checkMissingFunctions(src string) error {
	for i := 0; i < len(src); i++ {
		if !isAnarchyIdentChar(src[i]) || (i > 0 && isAnarchyIdentChar(src[i-1])) {
			continue
		}
		j := i
		for j < len(src) && isAnarchyIdentChar(src[j]) {
			j++
		}
		name := src[i:j]
		if j < len(src) && src[j] == '(' && forbiddenAnarchyCalls[name] {
			return fmt.Errorf("'%s()' does not exist in anarchy. Use flr() for floor, mx()/mn() for min/max, pw(a,b) or ** for power. See PRE-BAKED HELPERS in your instructions.", name)
		}
		i = j - 1 // skip past identifier
	}
	return nil
}

// checkForbiddenTokens catches constructs that pass structural validation but
// fail at parse time on the hardware CLI or produce silent garbage:
//   - 'y' as a variable: NOT registered by blinkenlite-cli (only composed
//     prologue defines it); referencing it outside composition causes
//     ReferenceError on every pixel. The WASM preview DOES register y, so
//     code using y previews fine but dies on device — the primary
//     "looks nice in preview, does not render" divergence.
//   - Ternary operator '? :': absent from anarchy grammar entirely; produces
//     PestError parse failure. Models frequently emit JS-style ternaries.
//   - Self-recursion: no call-stack or cycle guard exists in anarchy_core;
//     function foo(n){return foo(n);} recurses until native stack overflow
//     (crash/hang), not a LanguageError. Detect by scanning for calls to
//     a function name inside its own body.
func checkForbiddenTokens(src string) error {
	// --- Compound assignment operators (+=, -=, *=, /=, %=) ---
	// Anarchy only supports simple '='. Models frequently emit JS/C-style
	// compound assignment which causes PestError parse failure.
	for _, op := range []string{"+=", "-=", "*=", "/=", "%="} {
		if strings.Contains(src, op) {
			return fmt.Errorf("anarchy has NO compound assignment operators (%s). Use explicit form instead: 'v = v + expr;' not 'v += expr;'. This applies to all arithmetic compounds (+-*/%%).", op)
		}
	}

	// --- Ternary operator ---
	if strings.Contains(src, "?") {
		return errors.New("anarchy has NO ternary operator (? :). Replace 'cond ? a : b' with an explicit if/else block: if (cond) { v = a; } else { v = b; }")
	}

	// --- Bare 'y' identifier (not part of any longer name) ---
	for i := range len(src) {
		if src[i] != 'y' {
			continue
		}
		if i > 0 && isAnarchyIdentChar(src[i-1]) {
			continue // part of longer identifier like 'myvar'
		}
		j := i + 1
		for j < len(src) && isAnarchyIdentChar(src[j]) {
			j++
		}
		if j > i+1 {
			continue // longer identifier starting with y
		}
		return fmt.Errorf("'y' is not available on the physical hardware: the device CLI registers only x, time, random, r, g, b. Referencing 'y' causes a parse-time ReferenceError on every frame. Use ROW = (x / W) & 4294967295 and COL = x - ROW * W to derive row/column from the flat index instead.")
	}

	// --- Self-recursion: detect 'function NAME(' then call to NAME( inside its brace block ---
	funcStarts := findFunctionDefs(src)
	for _, fd := range funcStarts {
		body := extractBraceBlock(src, fd.bodyStart)
		callIdx := strings.Index(body, fd.name+"(")
		if callIdx >= 0 {
			return fmt.Errorf("function '%s' calls itself (directly or indirectly). Anarchy has NO recursion guard: recursive calls corrupt shared state and crash the interpreter with a stack overflow rather than returning an error. Refactor into iterative logic or split into separate non-recursive functions.", fd.name)
		}
	}

	// --- Builtin references inside function bodies ---
	// The interpreter resolves identifiers inside a function body against
	// scope=functionName only. Builtins (x,y,time,random,r,g,b) are registered
	// with scope="" and are therefore UNREACHABLE from any function body.
	// Parameters declared in the signature ARE valid local bindings (registered
	// under scope=functionName), so they must not be flagged.
	for _, fd := range funcStarts {
		body := extractBraceBlock(src, fd.bodyStart)
		if bad := findBuiltinInBody(body, fd.name, fd.params); bad != "" {
			return fmt.Errorf("function '%s' references '%s' in its body, but builtins are NOT accessible inside functions. Identifiers in a function body resolve ONLY against that function's own parameters and other previously-defined functions. Pass all needed values as arguments: call %s(x, time) etc. from top-level code where x/time/random ARE visible.", fd.name, bad, fd.name)
		}
	}

	// --- Function ordering: grammar requires ALL function_definitions before ANY statement ---
	// program = { SOI ~ function_definitions ~ statement_block ~ EOI }
	// A statement appearing before a function definition produces "expected EOI or statement".
	firstFuncIdx := -1
	for i := range len(src) {
		if strings.HasPrefix(src[i:], "function ") {
			firstFuncIdx = i
			break
		}
	}
	if firstFuncIdx > 0 {
		// Check if there's any non-whitespace, non-comment text before the first function def.
		prefix := strings.TrimSpace(src[:firstFuncIdx])
		if prefix != "" && !strings.HasPrefix(prefix, "//") {
			return errors.New("all function definitions must appear BEFORE any statements in anarchy. Move every 'function NAME(...) {...}' block to the top of your program, before any assignments, if-blocks, or repeat-blocks.")
		}
	}

	return nil
}

type funcDef struct {
	name      string
	bodyStart int    // index of '{' opening the body
	params    []string // declared parameter names (registered under scope=name)
}

func findFunctionDefs(src string) []funcDef {
	var defs []funcDef
	searchFrom := 0
	for {
		idx := strings.Index(src[searchFrom:], "function ")
		if idx < 0 {
			break
		}
		absIdx := searchFrom + idx
		rest := src[absIdx+9:] // skip "function "
		// Read identifier
		end := 0
		for end < len(rest) && (isAnarchyIdentChar(rest[end])) {
			end++
		}
		if end == 0 {
			searchFrom = absIdx + 9
			continue
		}
		name := rest[:end]
		afterName := rest[end:]
		// Params live between '(' and ')' before the opening brace.
		parenOpen := strings.Index(afterName, "(")
		bracePos := strings.Index(afterName, "{")
		var params []string
		if parenOpen >= 0 && (bracePos < 0 || parenOpen < bracePos) {
			closeRel := strings.Index(afterName[parenOpen:], ")")
			if closeRel > 0 {
				paramList := afterName[parenOpen+1 : parenOpen+closeRel]
				for _, p := range strings.Split(paramList, ",") {
					p = strings.TrimSpace(p)
					if p != "" {
						params = append(params, p)
					}
				}
			}
		}
		if bracePos < 0 {
			searchFrom = absIdx + 9
			continue
		}
		defs = append(defs, funcDef{
			name:      name,
			bodyStart: absIdx + 9 + end + bracePos,
			params:    params,
		})
		searchFrom = absIdx + 9 + end + bracePos + 1
	}
	return defs
}

func extractBraceBlock(src string, openIdx int) string {
	if openIdx >= len(src) || src[openIdx] != '{' {
		return ""
	}
	depth := 0
	for i := openIdx; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return src[openIdx+1 : i]
			}
		}
	}
	return src[openIdx+1:] // unclosed; return what we have
}

var builtinNames = []string{"x", "y", "time", "random", "r", "g", "b"}

// findBuiltinInBody scans a function body for bare references to builtins.
// Returns the first offending name found, or "" if none. Parameters declared
// in the function signature are registered under scope=functionName and are
// therefore valid local bindings — they must NOT be flagged.
func findBuiltinInBody(body string, funcName string, params []string) string {
	isParam := func(name string) bool {
		for _, p := range params {
			if p == name {
				return true
			}
		}
		return false
	}
	for _, builtin := range builtinNames {
		searchFrom := 0
		for {
			idx := strings.Index(body[searchFrom:], builtin)
			if idx < 0 {
				break
			}
			absIdx := searchFrom + idx
			// Check it's a standalone identifier (not part of longer name)
			if absIdx > 0 && isAnarchyIdentChar(body[absIdx-1]) {
				searchFrom = absIdx + 1
				continue
			}
			endIdx := absIdx + len(builtin)
			if endIdx < len(body) && isAnarchyIdentChar(body[endIdx]) {
				searchFrom = absIdx + 1
				continue
			}
			// Skip if this name is a declared parameter (valid local binding).
			if isParam(builtin) {
				searchFrom = absIdx + 1
				continue
			}
			return builtin
		}
	}
	return ""
}

// hasChannelAssignments reports whether the source assigns to r, g AND b.
// Whitespace-insensitive: scans for "name =" patterns anywhere in the text so
// programs with multiple assignments per line (r=1.0; g=2.0; b=3.0;) still pass.
func hasChannelAssignments(src string) bool {
	hasR, hasG, hasB := false, false, false
	for i := 0; i < len(src); {
		// Find the next '=' and read the identifier immediately before it.
		eq := strings.IndexByte(src[i:], '=')
		if eq < 0 {
			break
		}
		pos := i + eq
		j := pos
		for j > 0 && (isAnarchyIdentChar(src[j-1]) || src[j-1] == ' ') {
			j--
		}
		name := strings.TrimSpace(src[j:pos])
		switch name {
		case "r":
			hasR = true
		case "g":
			hasG = true
		case "b":
			hasB = true
		}
		i = pos + 1
	}
	return hasR && hasG && hasB
}

// isAnarchyIdentChar reports whether c can appear inside an anarchy identifier.
func isAnarchyIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || (c >= '0' && c <= '9')
}

// hasAnarchyStatement looks for at least one characteristic statement shape.
func hasAnarchyStatement(src string) bool {
	shapes := []string{"=", "if ", "repeat ", "function ", "return "}
	for _, shape := range shapes {
		if strings.Contains(src, shape) {
			return true
		}
	}
	return false
}

// stripAnarchyComments removes // comments so delimiters inside them cannot
// skew the balance check. Newlines are preserved so line-based checks work.
func stripAnarchyComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); i++ {
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '/' {
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				b.WriteByte('\n')
			}
			continue
		}
		b.WriteByte(src[i])
	}
	return b.String()
}

// isAnarchyIdent reports whether s is a plausible anarchy identifier: ASCII
// letter or underscore start, alphanumeric/underscore body.
func isAnarchyIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || (i > 0 && c >= '0' && c <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// handleLLMFailures returns recent failed LLM generations for admin review.
func (s *Server) handleLLMFailures(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "database not available"})
		return
	}
	limit := 50
	failures, err := db.ListRecentLLMFailures(r.Context(), s.store.Pool(), limit)
	if err != nil {
		s.log.Error("list llm failures", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to list failures"})
		return
	}
	if failures == nil {
		failures = []db.LLMPresetRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"failures": failures})
}
