// LLM prompt-to-code API: POST /api/llm/generate accepts a natural-language
// prompt, asks the configured generator for an anarchy program, validates it
// structurally, and retries with error feedback appended until it passes or
// maxRetries is exhausted. Altcha is applied globally by Server.Handler's
// Wrap(), so no per-route proof-of-work wiring lives here.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/5731la/blinkenlite-webscale/internal/db"
	"github.com/5731la/blinkenlite-webscale/internal/llm"
)

const (
	// llmMaxRetries is the number of generation attempts before giving up.
	llmMaxRetries = 5
	// llmMaxPromptBytes bounds user input; generation cost scales with it.
	llmMaxPromptBytes = 8 << 10
	// llmMaxCodeBytes matches sender.MaxCodeBytes: generated code destined
	// for the send path can never exceed it anyway.
	llmMaxCodeBytes = 64 << 10
)

// SetGenerator attaches the LLM generator after construction (called by main).
func (s *Server) SetGenerator(g llm.Generator) { s.gen = g }

type llmGenerateRequest struct {
	Prompt string `json:"prompt"`
}

func (s *Server) registerLLMRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/llm/generate", s.handleLLMGenerate)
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
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error()})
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
		// Store pre-feedback entry so later rating updates have a row to attach to.
		msgs := make([]any, len(result.Messages))
		for i, m := range result.Messages {
			msgs[i] = map[string]string{"role": m.Role, "content": m.Content}
		}
		fbErr := db.RecordLLMFeedback(r.Context(), s.store.Pool(), prompt, msgs, result.Code, result.Code, 0, "")
		if fbErr != nil {
			s.log.Error("failed to pre-record llm feedback", "err", fbErr)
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
		if verr := validateAnarchy(result.Code); verr == nil {
			if len(result.Code) > llmMaxCodeBytes {
				lastErr = fmt.Errorf("generated code exceeds %d bytes", llmMaxCodeBytes)
				attempts = append(attempts, db.LLMFailureAttempt{Output: result.Code, ValidationError: lastErr.Error()})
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
			// Check if preceded by digit+dot/digit and followed by digit/+/-
			j := i - 1
			for j >= 0 && ((src[j] >= '0' && src[j] <= '9') || src[j] == '.') {
				j--
			}
			k := i + 1
			if k < len(src) && ((src[k] >= '0' && src[k] <= '9') || src[k] == '+' || src[k] == '-') {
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

	if !hasChannelAssignments(src) {
		return errors.New("program must assign r, g, AND b somewhere. Add lines like: r = 255.0; g = 128.0; b = 0.0; near the end of the program.")
	}
	if !hasAnarchyStatement(src) {
		return errors.New("no recognizable anarchy statements found. Valid forms: 'name = expr;', 'if (cond) { ... }', 'repeat(i until N) { ... }', 'function name(a) { return expr; }'. Assignments always end with semicolons.")
	}
	return nil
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
