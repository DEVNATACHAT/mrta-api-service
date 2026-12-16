package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/models"
)

// Adapter connects to Ollama Cloud / on-prem OpenAI-compatible chat completions and on-prem /api/embed.
type Adapter struct {
	chatBaseURL string
	apiKey      string
	chatModel   string
	embedURL    string
	embedModel  string
	embedClient *http.Client
	chatClient  *http.Client
	cb          *adapters.CircuitBreaker
}

func NewAdapter(chatBaseURL, apiKey, chatModel, embedURL, embedModel string) *Adapter {
	return &Adapter{
		chatBaseURL: strings.TrimRight(chatBaseURL, "/"),
		apiKey:      apiKey,
		chatModel:   chatModel,
		embedURL:    strings.TrimRight(embedURL, "/"),
		embedModel:  embedModel,
		// Cold model load on the first local embedding request can exceed 10s.
		embedClient: &http.Client{Timeout: 30 * time.Second},
		chatClient:  &http.Client{}, // no fixed timeout — governed by request ctx cancellation
		cb:          adapters.NewCircuitBreaker(5, 30*time.Second, 30*time.Second),
	}
}

func (a *Adapter) ModelName() string { return a.chatModel }

func (a *Adapter) Health(ctx context.Context) string {
	if a.chatBaseURL == "" {
		return "degraded"
	}
	hCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(hCtx, http.MethodGet, a.chatBaseURL+"/models", nil)
	if a.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.apiKey)
	}
	resp, err := a.embedClient.Do(req)
	if err != nil {
		return "degraded"
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return "ok"
	}
	return "degraded"
}

func (a *Adapter) Embed(ctx context.Context, text string) ([]float32, error) {
	if a.embedURL == "" {
		return []float32{0.1, 0.2, 0.3}, nil
	}
	if !a.cb.Allow() {
		return nil, adapters.ErrCircuitOpen
	}
	payload, _ := json.Marshal(map[string]any{
		"model": a.embedModel,
		"input": text,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.embedURL+"/api/embed", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.embedClient.Do(req)
	if err != nil {
		a.cb.RecordFailure()
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return nil, fmt.Errorf("ollama embed status %d", resp.StatusCode)
	}
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) == 0 {
		return nil, fmt.Errorf("empty embedding response")
	}
	a.cb.RecordSuccess()
	return out.Embeddings[0], nil
}

func (a *Adapter) ChatStream(ctx context.Context, req adapters.ChatRequest, onToken func(string) error) (models.AiUsageStats, error) {
	if !a.cb.Allow() {
		return models.AiUsageStats{}, adapters.ErrCircuitOpen
	}
	model := req.Model
	if model == "" {
		model = a.chatModel
	}
	payload, _ := json.Marshal(map[string]any{
		"model":          model,
		"messages":       req.Messages,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.chatBaseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return models.AiUsageStats{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if a.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+a.apiKey)
	}

	resp, err := a.chatClient.Do(httpReq)
	if err != nil {
		if ctx.Err() == nil {
			a.cb.RecordFailure()
		}
		return models.AiUsageStats{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.cb.RecordFailure()
		return models.AiUsageStats{}, fmt.Errorf("ollama chat status %d", resp.StatusCode)
	}

	usage := models.AiUsageStats{}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return usage, err
		}
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			usage.PromptTokens = chunk.Usage.PromptTokens
			usage.CompletionTokens = chunk.Usage.CompletionTokens
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			txt := chunk.Choices[0].Delta.Content
			if usage.CompletionTokens == 0 {
				usage.CompletionTokens++
			}
			if err := onToken(txt); err != nil {
				return usage, err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return usage, err
	}
	a.cb.RecordSuccess()
	return usage, nil
}
