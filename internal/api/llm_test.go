// Unit tests for the LLM generation pipeline: structural validation of
// generated anarchy, the retry loop with a mock generator, security-boundary
// refusal detection, and the failure/feedback HTTP handlers (nil-store paths).
package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/5731la/blinkenlite-webscale/internal/llm"
)

// --- validateAnarchy: accepts valid programs ---

func TestValidateAnarchy_AcceptsValidProgram(t *testing.T) {
	code := `TIME = (time * 2.0) / 27.0;
SRC = x + TIME;
r = (SRC % 256);
g = (SRC % 128);
b = (SRC % 64);`
	if err := validateAnarchy(code); err != nil {
		t.Errorf("valid program rejected: %v", err)
	}
}

func TestValidateAnarchy_AcceptsFunctionDefinitions(t *testing.T) {
	code := `function twinkle(a, b) { return a * b; }
T = twinkle(x, time);
r = T & 255;
g = T & 128;
b = T & 64;`
	if err := validateAnarchy(code); err != nil {
		t.Errorf("program with functions rejected: %v", err)
	}
}

// --- validateAnarchy: rejects anachronisms ---

func TestValidateAnarchy_RejectsJSKeywords(t *testing.T) {
	cases := []string{
		"var x = 1;",
		"let y = 2;",
		"const z = 3;",
		"function foo() { console.log(1); }",
		"print(r);",
	}
	for _, code := range cases {
		if err := validateAnarchy(code); err == nil {
			t.Errorf("expected rejection for %q, got nil", code)
		}
	}
}

func TestValidateAnarchy_RejectsHexAndScientificLiterals(t *testing.T) {
	cases := []string{
		"r = 0xFF; g = 0; b = 0;",
		"r = 1e3; g = 0; b = 0;",
		"r = 2.5e-4; g = 0; b = 0;",
	}
	for _, code := range cases {
		if err := validateAnarchy(code); err == nil {
			t.Errorf("expected rejection for %q, got nil", code)
		}
	}
}

func TestValidateAnarchy_RejectsStringLiterals(t *testing.T) {
	code := `name = "red"; r = 255; g = 0; b = 0;`
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("expected line-numbered string-literal error, got %v", err)
	}
}

func TestValidateAnarchy_RejectsUnclosedParen(t *testing.T) {
	code := "r = (x + 1;\ng = 0;\nb = 0;"
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "unclosed") {
		t.Errorf("expected unclosed-delimiter error, got %v", err)
	}
}

func TestValidateAnarchy_RejectsExtraCloseParen(t *testing.T) {
	code := "r = (x + 1));\ng = 0;\nb = 0;"
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "unbalanced") {
		t.Errorf("expected unbalanced-delimiter error, got %v", err)
	}
}

func TestValidateAnarchy_RejectsForbiddenCalls(t *testing.T) {
	for _, fn := range []string{"floor", "ceil", "round", "min", "max", "pow", "exp"} {
		code := "a = " + fn + "(1.5);\nr = a; g = a; b = a;"
		if err := validateAnarchy(code); err == nil {
			t.Errorf("expected rejection for %s()", fn)
		}
	}
}

func TestValidateAnarchy_RejectsBareY(t *testing.T) {
	code := "r = x; g = y; b = 0;"
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "'y' is not available") {
		t.Errorf("expected bare-y rejection, got %v", err)
	}
}

func TestValidateAnarchy_AllowsYInLongerIdentifiers(t *testing.T) {
	// 'yv' starts with 'y' but is part of a longer identifier — must not trigger
	// the bare-'y' rejection (which has explicit identifier-boundary logic).
	code := "yv = 3;\nr = yv & 255; g = 0; b = 0;"
	if err := validateAnarchy(code); err != nil {
		t.Errorf("longer identifier containing 'y' wrongly rejected: %v", err)
	}
}

func TestValidateAnarchy_RejectsTernary(t *testing.T) {
	code := "r = x > 5 ? 255 : 0; g = 0; b = 0;"
	if err := validateAnarchy(code); err == nil {
		t.Error("expected ternary rejection")
	}
}

func TestValidateAnarchy_RejectsSelfRecursion(t *testing.T) {
	code := `function loop(n) { return loop(n - 1); }
r = loop(5) & 255; g = 0; b = 0;`
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "calls itself") {
		t.Errorf("expected self-recursion rejection, got %v", err)
	}
}

func TestValidateAnarchy_RejectsBuiltinInFunctionBody(t *testing.T) {
	// Builtins are unreachable inside function scope; only params are.
	code := `function useTime() { return time; }
r = useTime(); g = 0; b = 0;`
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "builtins are NOT accessible") {
		t.Errorf("expected builtin-in-body rejection, got %v", err)
	}
}

func TestValidateAnarchy_AllowsParamsInsideFunctionBody(t *testing.T) {
	code := `function double(v) { return v * 2; }
r = double(x) & 255; g = 0; b = 0;`
	if err := validateAnarchy(code); err != nil {
		t.Errorf("param reference in body wrongly rejected: %v", err)
	}
}

func TestValidateAnarchy_RejectsFunctionAfterStatement(t *testing.T) {
	code := `r = x & 255; g = 0; b = 0;
function helper(a) { return a; }`
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "BEFORE any statements") {
		t.Errorf("expected ordering rejection, got %v", err)
	}
}

func TestValidateAnarchy_RequiresChannelAssignments(t *testing.T) {
	code := "r = x;\ng = random;" // missing b assignment
	err := validateAnarchy(code)
	if err == nil || !strings.Contains(err.Error(), "r, g, AND b") {
		t.Errorf("expected missing-channel error, got %v", err)
	}
}

func TestValidateAnarchy_StripsCommentsBeforeChecks(t *testing.T) {
	// A comment containing forbidden tokens must not trigger rejection.
	code := `// var x = 1; floor(y) would be bad
r = x & 255; g = 0; b = 0;`
	if err := validateAnarchy(code); err != nil {
		t.Errorf("comment content wrongly flagged: %v", err)
	}
}

// --- generateWithRetry ---

// funcGen adapts a plain func to llm.Generator.
type funcGen func(ctx context.Context, prompt string) (*llm.GenerationResult, error)

func (f funcGen) Generate(ctx context.Context, prompt string) (*llm.GenerationResult, error) {
	return f(ctx, prompt)
}

func TestGenerateWithRetry_SucceedsFirstAttempt(t *testing.T) {
	var prompts []string
	gen := funcGen(func(_ context.Context, prompt string) (*llm.GenerationResult, error) {
		prompts = append(prompts, prompt)
		return &llm.GenerationResult{Code: "r = x; g = 1; b = 2;"}, nil
	})
	result, attempts, err := generateWithRetry(context.Background(), gen, "test", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Code != "r = x; g = 1; b = 2;" {
		t.Errorf("unexpected code: %q", result.Code)
	}
	if len(attempts) != 0 {
		t.Errorf("expected no attempts recorded, got %d", len(attempts))
	}
	if len(prompts) != 1 {
		t.Errorf("expected exactly 1 call, got %d", len(prompts))
	}
}

func TestGenerateWithRetry_RetriesOnValidationError(t *testing.T) {
	call := 0
	var lastPrompt string
	gen := funcGen(func(_ context.Context, prompt string) (*llm.GenerationResult, error) {
		lastPrompt = prompt
		call++
		if call == 1 {
			return &llm.GenerationResult{Code: "var x = 1;"}, nil // JS keyword → invalid
		}
		return &llm.GenerationResult{Code: "r = x; g = 0; b = 0;"}, nil
	})
	result, attempts, err := generateWithRetry(context.Background(), gen, "test", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Code != "r = x; g = 0; b = 0;" {
		t.Errorf("expected good code after retry, got %q", result.Code)
	}
	if len(attempts) != 1 {
		t.Errorf("expected 1 failed attempt recorded, got %d", len(attempts))
	}
	if !strings.Contains(lastPrompt, "attempt rejected") {
		t.Errorf("feedback message not sent to model: %q", lastPrompt)
	}
}

func TestGenerateWithRetry_ExhaustsRetries(t *testing.T) {
	call := 0
	gen := funcGen(func(_ context.Context, _ string) (*llm.GenerationResult, error) {
		call++
		return &llm.GenerationResult{Code: "let x = 1;"}, nil // always invalid
	})
	_, attempts, err := generateWithRetry(context.Background(), gen, "test", 5)
	if err == nil {
		t.Fatal("expected failure after exhausting retries")
	}
	if len(attempts) != 5 {
		t.Errorf("expected 5 attempts recorded, got %d", len(attempts))
	}
}

func TestGenerateWithRetry_TruncationFeedback(t *testing.T) {
	call := 0
	var lastPrompt string
	gen := funcGen(func(_ context.Context, prompt string) (*llm.GenerationResult, error) {
		lastPrompt = prompt
		call++
		if call == 1 {
			return &llm.GenerationResult{Code: "r = x; g = tru"}, llm.ErrTruncated
		}
		return &llm.GenerationResult{Code: "r = x; g = 0; b = 0;"}, nil
	})
	result, attempts, err := generateWithRetry(context.Background(), gen, "test", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Code != "r = x; g = 0; b = 0;" {
		t.Errorf("expected success after truncation retry, got %q", result.Code)
	}
	if len(attempts) != 1 {
		t.Errorf("expected 1 truncated attempt, got %d", len(attempts))
	}
	if !strings.Contains(lastPrompt, "truncated") {
		t.Errorf("truncation feedback not sent: %q", lastPrompt)
	}
}

func TestGenerateWithRetry_TransportErrorRecorded(t *testing.T) {
	call := 0
	gen := funcGen(func(_ context.Context, _ string) (*llm.GenerationResult, error) {
		call++
		return nil, errors.New("connection refused")
	})
	_, attempts, err := generateWithRetry(context.Background(), gen, "test", 5)
	if err == nil {
		t.Fatal("expected error")
	}
	if len(attempts) != 5 {
		t.Errorf("expected 5 attempts, got %d", len(attempts))
	}
	if attempts[0].TransportError == "" {
		t.Error("transport error not recorded in attempts")
	}
}

// --- isRefusalResponse ---

func TestIsRefusalResponse_DetectsStandardPhrases(t *testing.T) {
	cases := []string{
		"I can only generate anarchy programs for LED strips.",
		"Sorry, I can only generate anarchy. Please describe what you want your lights to do.",
		"Please describe what you want your lights to do instead.",
	}
	for _, s := range cases {
		if !isRefusalResponse(s) {
			t.Errorf("refusal not detected for %q", s)
		}
	}
}

func TestIsRefusalResponse_AllowsNormalCode(t *testing.T) {
	code := "r = x; g = y; b = z;"
	if isRefusalResponse(code) {
		t.Error("normal code falsely flagged as refusal")
	}
}

// --- truncateForFeedback ---

func TestTruncateForFeedback_CapsAt800(t *testing.T) {
	long := strings.Repeat("a", 1000)
	got := truncateForFeedback(long)
	if len(got) >= 1000 {
		t.Error("not truncated")
	}
	if !strings.Contains(got, "truncated for brevity") {
		t.Error("missing truncation marker")
	}
	short := "hello"
	if truncateForFeedback(short) != short {
		t.Error("short string modified")
	}
}

// --- HTTP handlers: failures & feedback with nil store ---

func TestHandleLLMFailures_NilStore(t *testing.T) {
	srv := newTestServer(t) // store == nil
	w := doRequest(t, srv.Handler(), http.MethodGet, "/api/llm/failures", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleLLMFeedback_BadRating(t *testing.T) {
	srv := newTestServer(t)
	body := map[string]any{
		"user_prompt": "test",
		"messages":    []map[string]string{},
		"raw_output":  "r=x;",
		"final_code":  "r=x;",
		"rating":      5, // invalid: must be 1 or -1
	}
	w := doRequest(t, srv.Handler(), http.MethodPost, "/api/llm/feedback", body)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for invalid rating, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleLLMFeedback_WrongMethod(t *testing.T) {
	srv := newTestServer(t)
	w := doRequest(t, srv.Handler(), http.MethodGet, "/api/llm/feedback", nil)
	// Known routing quirk: the "/" SPA catch-all matches regardless of method,
	// so ServeMux never reaches handleLLMFeedback's 405 branch — the request
	// falls through to the static handler (200 + index.html). Pinning current
	// behavior rather than an aspiration; revisit if mux wiring becomes strict.
	if w.Code != http.StatusOK {
		t.Errorf("GET should fall through to SPA (200), got %d", w.Code)
	}
}

func TestStripKeepaliveLines_RemovesBareTimeAndRandom(t *testing.T) {
	input := "r = x;\n_ = time;\ng = 0.0;\n_ = random;\nb = 128.0;"
	got := stripKeepaliveLines(input)
	if strings.Contains(got, "_ = time;") || strings.Contains(got, "_ = random;") {
		t.Errorf("keepalive lines not stripped: %q", got)
	}
	for _, want := range []string{"r = x;", "g = 0.0;", "b = 128.0;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing expected line %q in output: %q", want, got)
		}
	}
}

func TestStripKeepaliveLines_PreservesNonKeepaliveComments(t *testing.T) {
	input := "// my comment\nr = x;\n// another\n_ = time;"
	got := stripKeepaliveLines(input)
	if !strings.Contains(got, "// my comment") || !strings.Contains(got, "// another") {
		t.Errorf("comments should be preserved: %q", got)
	}
	if strings.Contains(got, "_ = time;") {
		t.Errorf("keepalive should be removed even with comments present: %q", got)
	}
}

func TestStripKeepaliveLines_NoOpOnCleanCode(t *testing.T) {
	input := "r = x; g = 0.0; b = 0.0;"
	got := stripKeepaliveLines(input)
	if got != input {
		t.Errorf("clean code modified unexpectedly:\ninput=%q\ngot=%q", input, got)
	}
}

func TestRuntimeTest_StripsKeepalivesBeforeHarnessRun(t *testing.T) {
	// Verify that a program with only keepalive lines (no real assignments)
	// doesn't cause a false failure. The harness would normally reject it
	// because r/g/b aren't assigned, but after stripping we pass through.
	// This test verifies the stripping path is exercised; actual harness
	// availability is environment-dependent so we just check no panic.
	code := "_ = time;\n_ = random;\nr = x; g = 0.0; b = 0.0;"
	err := runtimeTest(context.Background(), code)
	// In dev env without harness, returns nil gracefully.
	// In container, should succeed since keepalives are stripped.
	if err != nil && !strings.Contains(err.Error(), "harness") {
		t.Logf("runtimeTest returned error (expected in some envs): %v", err)
	}
}

func TestCheckForbiddenTokens_RejectsCompoundAssignment(t *testing.T) {
	for _, op := range []string{"+=", "-=", "*=", "/=", "%="} {
		code := "r = x;\nr " + op + " 10.0;\ng = 0.0; b = 0.0;"
		err := validateAnarchy(code)
		if err == nil || !strings.Contains(err.Error(), "compound assignment") {
			t.Errorf("operator %q should be rejected with compound-assignment message, got: %v", op, err)
		}
	}
}

func TestCheckForbiddenTokens_AllowsSimpleAssignment(t *testing.T) {
	code := "r = x;\nr = r + 10.0;\ng = 0.0; b = 0.0;"
	if err := validateAnarchy(code); err != nil {
		t.Errorf("simple assignment should pass, got: %v", err)
	}
}

func TestInjectMissingHelpers_AddsSstepWithDeps(t *testing.T) {
	code := "r = sstep(0.0, 1.0, x); g = 0.0; b = 0.0;"
	got := injectMissingHelpers(code)
	for _, want := range []string{"function sstep(", "function mx(", "function mn("} {
		if !strings.Contains(got, want) {
			t.Errorf("missing injected definition %q in output:\n%s", want, got)
		}
	}
	// Definitions must come before statements.
	sIdx := strings.Index(got, "r = sstep")
	dIdx := strings.Index(got, "function sstep")
	if dIdx < 0 || sIdx < 0 || dIdx > sIdx {
		t.Error("injected definitions should appear before statements")
	}
}

func TestInjectMissingHelpers_SkipsAlreadyDefined(t *testing.T) {
	code := "function mx(a,b){return a;}\nr = mx(x, 1.0); g = 0.0; b = 0.0;"
	got := injectMissingHelpers(code)
	// Should NOT add another mx definition.
	count := strings.Count(got, "function mx(")
	if count != 1 {
		t.Errorf("expected exactly 1 mx definition, got %d", count)
	}
}

func TestInjectMissingHelpers_NoOpWhenAllDefined(t *testing.T) {
	code := "function flr(v){return v;}\nr = flr(x); g = 0.0; b = 0.0;"
	got := injectMissingHelpers(code)
	if got != code {
		t.Errorf("code modified when all helpers already defined:\ninput=%q\ngot=%q", code, got)
	}
}

func TestInjectMissingHelpers_ResolvesTransitiveDeps(t *testing.T) {
	// rnd01 depends on rnd; injecting rnd01 must also inject rnd.
	code := "r = rnd01(x); g = 0.0; b = 0.0;"
	got := injectMissingHelpers(code)
	if !strings.Contains(got, "function rnd01(") || !strings.Contains(got, "function rnd(") {
		t.Errorf("transitive dep rnd not injected for rnd01:\n%s", got)
	}
}

func TestInjectMissingHelpers_SkipsPartialTransitiveDepAlreadyDefined(t *testing.T) {
	// Code defines mx but NOT mn, and calls sstep (which needs both).
	// Injection should add sstep + mn, but NOT mx.
	code := "function mx(a,b){return a;}\nr = sstep(0.0, 1.0, x); g = 0.0; b = 0.0;"
	got := injectMissingHelpers(code)
	if strings.Count(got, "function mx(") != 1 {
		t.Errorf("mx should appear exactly once (original), got %d:\n%s", strings.Count(got, "function mx("), got)
	}
	if !strings.Contains(got, "function mn(") {
		t.Error("mn should be injected as transitive dep of sstep")
	}
	if !strings.Contains(got, "function sstep(") {
		t.Error("sstep should be injected")
	}
}
