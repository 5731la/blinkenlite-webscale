package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDisabledGenerator(t *testing.T) {
	g := NewDisabled()
	_, err := g.Generate(context.Background(), "rainbow")
	if err != ErrDisabled {
		t.Errorf("expected ErrDisabled, got %v", err)
	}
}

func TestFromConfig_DisabledWhenNoEndpoint(t *testing.T) {
	g := FromConfig(true, "", "", "")
	if _, err := g.Generate(context.Background(), "x"); err != ErrDisabled {
		t.Errorf("empty endpoint should disable: %v", err)
	}
	g = FromConfig(false, "https://example.com", "k", "m")
	if _, err := g.Generate(context.Background(), "x"); err != ErrDisabled {
		t.Errorf("enabled=false should disable: %v", err)
	}
}

func TestOpenAICompatible_HappyPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing auth header")
		}
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "test-model" {
			t.Errorf("model mismatch: %s", req.Model)
		}
		if len(req.Messages) != 2 || req.Messages[0].Role != "system" {
			t.Errorf("unexpected messages: %+v", req.Messages)
		}
		if !strings.Contains(req.Messages[0].Content, "anarchy") {
			t.Errorf("system prompt missing language contract")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatResponse{
			Choices: []struct {
				Message      chatMessage `json:"message"`
				FinishReason string      `json:"finish_reason"`
			}{{Message: chatMessage{Role: "assistant", Content: "```anarchy\nr=x;\n```"}, FinishReason: "stop"}},
		})
	}))
	defer srv.Close()

	g := NewOpenAICompatible(Options{Endpoint: srv.URL, APIKey: "test-key", Model: "test-model"})
	result, err := g.Generate(context.Background(), "make it red")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if strings.Contains(result.Code, "```") {
		t.Errorf("markdown fences not stripped: %q", result.Code)
	}
	if !strings.Contains(result.Code, "r=x;") {
		t.Errorf("code body lost: %q", result.Code)
	}
}

func TestOpenAICompatible_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer srv.Close()

	g := NewOpenAICompatible(Options{Endpoint: srv.URL})
	_, err := g.Generate(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("expected 429 surfaced, got %v", err)
	}
}

func TestOpenAICompatible_EmptyChoice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(chatResponse{})
	}))
	defer srv.Close()

	g := NewOpenAICompatible(Options{Endpoint: srv.URL})
	if _, err := g.Generate(context.Background(), "hi"); err == nil {
		t.Error("expected error on empty choices")
	}
}

func TestSystemPromptContainsLanguageContract(t *testing.T) {
	required := []string{
		// runtime variables + hardware context
		"x", "y", "time", "random", "r, g, b", "WS2812B", "1032",
		// builtins
		"sin", "cos", "tan", "asin", "acos", "atan", "abs", "sqrt", "log", "len",
		// statements + structure
		"if (cond)", "repeat(i until N)", "return expr", "function name(a, b)",
		// types + semantics the model must not guess
		"TUPLES", "BASE-2", "No markdown fences", "EXTENSIVE",
	}
	for _, s := range required {
		if !strings.Contains(systemPrompt, s) {
			t.Errorf("system prompt missing %q", s)
		}
	}
	// Single-letter channel assignments must appear as literal text somewhere.
	for _, ch := range []string{"r=", "g=", "b="} {
		if !strings.Contains(systemPrompt, ch) {
			t.Errorf("system prompt missing %q assignment example", ch)
		}
	}
}

func TestOpenAICompatible_MarkdownFenceVariants(t *testing.T) {
	cases := []struct{ name, raw, want string }{
		{"anarchy-fence", "```anarchy\nr = x;\n```", "r = x;"},
		{"plain-fence", "```\nr = x;\n```", "r = x;"},
		{"leading-only-fence", "```anarchy\nr = x;", "r = x;"},
		{"no-fences", "r = x;", "r = x;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(chatResponse{
					Choices: []struct {
						Message      chatMessage `json:"message"`
						FinishReason string      `json:"finish_reason"`
					}{{Message: chatMessage{Role: "assistant", Content: tc.raw}, FinishReason: "stop"}},
				})
			}))
			defer srv.Close()
			g := NewOpenAICompatible(Options{Endpoint: srv.URL})
			result, err := g.Generate(context.Background(), "test")
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			if result.Code != tc.want {
				t.Errorf("got %q, want %q", result.Code, tc.want)
			}
		})
	}
}

func TestOpenAICompatible_TruncatedFinishesLength(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(chatResponse{
			Choices: []struct {
				Message      chatMessage `json:"message"`
				FinishReason string      `json:"finish_reason"`
			}{{Message: chatMessage{Role: "assistant", Content: "r = x;\ng ="}, FinishReason: "length"}},
		})
	}))
	defer srv.Close()

	g := NewOpenAICompatible(Options{Endpoint: srv.URL})
	result, err := g.Generate(context.Background(), "long program")
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("expected ErrTruncated, got %v", err)
	}
	if result == nil || result.Code == "" {
		t.Fatal("partial code should still be returned for feedback context")
	}
	if !strings.Contains(result.Code, "r = x;") {
		t.Errorf("partial content lost: %q", result.Code)
	}
}

func TestOpenAICompatible_ResponseSizeCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Emit a JSON body larger than the 1 MiB cap; reader stops at cap
		// so decode fails on truncated JSON → error, not hang.
		big := strings.Repeat("x", 2<<20)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + big))
	}))
	defer srv.Close()

	g := NewOpenAICompatible(Options{Endpoint: srv.URL})
	_, err := g.Generate(context.Background(), "huge response")
	if err == nil {
		t.Error("expected decode error for over-cap response, got nil")
	}
}

func TestOpenAICompatible_NoAuthHeaderWhenKeyEmpty(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(chatResponse{
			Choices: []struct {
				Message      chatMessage `json:"message"`
				FinishReason string      `json:"finish_reason"`
			}{{Message: chatMessage{Content: "r=1;"}, FinishReason: "stop"}},
		})
	}))
	defer srv.Close()

	g := NewOpenAICompatible(Options{Endpoint: srv.URL}) // no APIKey
	if _, err := g.Generate(context.Background(), "hi"); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if gotAuth != "" {
		t.Errorf("expected no Authorization header with empty key, got %q", gotAuth)
	}
}
