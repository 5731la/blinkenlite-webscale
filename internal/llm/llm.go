// Package llm provides the generation seam for the optional LLM prompt mode.
// When disabled (default), Generate returns ErrDisabled and the API layer
// responds 503. When enabled, an OpenAI-compatible chat/completions endpoint
// is called with a system prompt containing the anarchy language contract.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrDisabled is returned by the disabled generator.
var ErrDisabled = errors.New("llm: mode is not configured")

// Generator produces anarchy code from a natural-language prompt.
type Generator interface {
	Generate(ctx context.Context, prompt string) (string, error)
}

// Options configures the enabled generator.
type Options struct {
	Endpoint string // e.g. https://api.openai.com/v1/chat/completions
	APIKey   string
	Model    string
	MaxTokens int
	Timeout   time.Duration
}

type disabledGen struct{}

// NewDisabled returns a generator that always fails with ErrDisabled.
func NewDisabled() Generator { return &disabledGen{} }

func (d *disabledGen) Generate(_ context.Context, _ string) (string, error) {
	return "", ErrDisabled
}

// NewOpenAICompatible returns a generator calling an OpenAI-shaped endpoint.
// It accepts any server implementing POST {endpoint} with JSON body
// {model, messages:[{role,content}], max_tokens} and reading back
// choices[0].message.content — which covers OpenAI, Azure, LiteLLM, Ollama,
// vLLM, llama.cpp servers, and most local gateways.
func NewOpenAICompatible(opts Options) Generator {
	if opts.Timeout == 0 {
		opts.Timeout = 60 * time.Second
	}
	if opts.Model == "" {
		opts.Model = "gpt-4o-mini"
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = 2048
	}
	return &openAIGen{opts: opts}
}

type openAIGen struct{ opts Options }

const systemPrompt = `You write programs in "anarchy", a tiny shader-like language for LED strips.

RUNTIME VARIABLES (read/write, floats):
  x      pixel coordinate along the strip (0..1031 for a 1032-LED strip)
  y      secondary coordinate (use for 2D patterns; map via row/col if needed)
  time   milliseconds since stream start (divide by 1000 for seconds)
  random per-frame random value 0..1
  r, g, b   OUTPUT color channels; set these every frame (0..255)

OPERATORS: + - * / % ** & | ^ << >> == != < > <= >= && || !
FUNCTIONS: sin cos tan asin acos atan abs sqrt log len
STATEMENTS: assignment `+"`v = expr;`"+`, if (cond){...} else {...}, repeat(i until N){...},
  function name(args){ ... return expr; }, comments //.
TUPLES: [a,b,c] with index t[0]; len(t) gives length.

CONSTRAINTS:
- No IO, no syscalls, no loops other than repeat.
- Programs run forever; use `+"`time`"+` for animation, never block.
- Keep programs under ~4KB; prefer simple math over nested conditionals.
- Output ONLY the anarchy program text, no markdown fences, no explanation.`

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string          `json:"model"`
	Messages    []chatMessage   `json:"messages"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
	Temperature float64         `json:"temperature"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (g *openAIGen) Generate(ctx context.Context, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, g.opts.Timeout)
	defer cancel()

	body, err := json.Marshal(chatRequest{
		Model:       g.opts.Model,
		Messages:    []chatMessage{{Role: "system", Content: systemPrompt}, {Role: "user", Content: prompt}},
		MaxTokens:   g.opts.MaxTokens,
		Temperature: 0.7,
	})
	if err != nil {
		return "", fmt.Errorf("llm: marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.opts.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("llm: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if g.opts.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+g.opts.APIKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm: do request: %w", err)
	}
	defer resp.Body.Close()

	const maxResp = 1 << 20 // 1 MiB cap on response body
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResp))
	if err != nil {
		return "", fmt.Errorf("llm: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("llm: endpoint returned %d: %s", resp.StatusCode, truncate(string(data), 200))
	}

	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil {
		return "", fmt.Errorf("llm: decode response: %w", err)
	}
	if cr.Error != nil {
		return "", fmt.Errorf("llm: endpoint error: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return "", errors.New("llm: empty response (no choices)")
	}
	code := strings.TrimSpace(cr.Choices[0].Message.Content)
	// Strip accidental markdown fences some models add despite instructions.
	code = strings.TrimPrefix(code, "```anarchy")
	code = strings.TrimPrefix(code, "```")
	code = strings.TrimSuffix(code, "```")
	code = strings.TrimSpace(code)
	if code == "" {
		return "", errors.New("llm: model returned empty program")
	}
	return code, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// FromConfig builds the appropriate Generator from env-derived options.
func FromConfig(enabled bool, endpoint, apiKey, model string) Generator {
	if !enabled || endpoint == "" {
		return NewDisabled()
	}
	return NewOpenAICompatible(Options{Endpoint: endpoint, APIKey: apiKey, Model: model})
}