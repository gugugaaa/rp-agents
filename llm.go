package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type ModelClient interface {
	Complete(ctx context.Context, req ModelRequest) (string, error)
	CompleteStream(ctx context.Context, req ModelRequest, onDelta func(string)) (string, error)
}

type ModelRequest struct {
	Model           string
	System          string
	User            string
	Temperature     float64
	MaxTokens       int
	DisableThinking bool
}

type streamStats struct {
	FirstEventMS    int64
	FirstChoiceMS   int64
	FirstDeltaMS    int64
	LastDeltaMS     int64
	EventCount      int
	ChoiceCount     int
	DeltaCount      int
	EmptyDeltaCount int
	ReasoningCount  int
}

type DeepSeekClient struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	Proxy   string
	Logger  *RunLogger
}

func NewDeepSeekClient(cfg Config) *DeepSeekClient {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxyURL := strings.TrimSpace(cfg.ProxyURL)
	if proxyURL != "" {
		if parsed, err := url.Parse(proxyURL); err == nil {
			transport.Proxy = http.ProxyURL(parsed)
		}
	}
	return &DeepSeekClient{
		BaseURL: strings.TrimRight(cfg.BaseURL, "/"),
		APIKey:  cfg.APIKey,
		HTTP:    &http.Client{Timeout: 90 * time.Second, Transport: transport},
		Proxy:   proxyURL,
	}
}

func (c *DeepSeekClient) WithLogger(logger *RunLogger) *DeepSeekClient {
	c.Logger = logger
	return c
}

func (c *DeepSeekClient) Complete(ctx context.Context, req ModelRequest) (string, error) {
	return c.CompleteStream(ctx, req, nil)
}

func (c *DeepSeekClient) CompleteStream(ctx context.Context, req ModelRequest, onDelta func(string)) (string, error) {
	start := time.Now()
	stream := onDelta != nil
	body := chatRequest{
		Model: req.Model,
		Messages: []chatMessage{
			{Role: "system", Content: req.System},
			{Role: "user", Content: req.User},
		},
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
		Stream:      onDelta != nil,
	}
	if req.DisableThinking {
		body.Thinking = &thinkingConfig{Type: "disabled"}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		c.log("llm.request_error", map[string]any{
			"model":       req.Model,
			"stream":      stream,
			"duration_ms": time.Since(start).Milliseconds(),
			"error":       err.Error(),
		})
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		c.log("llm.request_error", map[string]any{
			"model":       req.Model,
			"stream":      stream,
			"duration_ms": time.Since(start).Milliseconds(),
			"error":       err.Error(),
		})
		return "", err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		c.log("llm.request_error", map[string]any{
			"model":       req.Model,
			"stream":      stream,
			"duration_ms": time.Since(start).Milliseconds(),
			"error":       err.Error(),
		})
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		err := fmt.Errorf("llm request failed: %s: %s", resp.Status, string(respBody))
		c.log("llm.request_error", map[string]any{
			"model":       req.Model,
			"stream":      stream,
			"status":      resp.Status,
			"duration_ms": time.Since(start).Milliseconds(),
			"error":       err.Error(),
		})
		return "", err
	}
	defer resp.Body.Close()

	if onDelta != nil {
		content, stats, err := readChatStream(resp.Body, start, onDelta)
		c.logCompletion(req, stream, start, len(raw), content, stats, err)
		return content, err
	}

	respBody, _ := io.ReadAll(resp.Body)

	var out chatResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		c.logCompletion(req, stream, start, len(raw), "", nil, err)
		return "", err
	}
	if len(out.Choices) == 0 {
		err := fmt.Errorf("llm response had no choices")
		c.logCompletion(req, stream, start, len(raw), "", nil, err)
		return "", err
	}
	content := strings.TrimSpace(out.Choices[0].Message.Content)
	if content == "" {
		err := fmt.Errorf("llm response content was empty")
		c.logCompletion(req, stream, start, len(raw), content, nil, err)
		return "", err
	}
	c.logCompletion(req, stream, start, len(raw), content, nil, nil)
	return content, nil
}

func (c *DeepSeekClient) logCompletion(req ModelRequest, stream bool, start time.Time, requestBytes int, content string, stats *streamStats, err error) {
	fields := map[string]any{
		"model":             req.Model,
		"stream":            stream,
		"duration_ms":       time.Since(start).Milliseconds(),
		"chars":             len([]rune(content)),
		"request_bytes":     requestBytes,
		"system_chars":      len([]rune(req.System)),
		"user_chars":        len([]rune(req.User)),
		"max_tokens":        req.MaxTokens,
		"delta_count":       0,
		"event_count":       0,
		"choice_count":      0,
		"empty_delta_count": 0,
		"reasoning_count":   0,
		"first_event_ms":    0,
		"first_choice_ms":   0,
		"first_delta_ms":    0,
		"last_delta_ms":     0,
	}
	if stats != nil {
		fields["delta_count"] = stats.DeltaCount
		fields["event_count"] = stats.EventCount
		fields["choice_count"] = stats.ChoiceCount
		fields["empty_delta_count"] = stats.EmptyDeltaCount
		fields["reasoning_count"] = stats.ReasoningCount
		fields["first_event_ms"] = stats.FirstEventMS
		fields["first_choice_ms"] = stats.FirstChoiceMS
		fields["first_delta_ms"] = stats.FirstDeltaMS
		fields["last_delta_ms"] = stats.LastDeltaMS
	}
	if err != nil {
		fields["error"] = err.Error()
		c.log("llm.request_error", fields)
		return
	}
	c.log("llm.request_done", fields)
}

func (c *DeepSeekClient) log(event string, fields map[string]any) {
	if c.Logger == nil {
		return
	}
	c.Logger.Event(event, fields)
}

func redactProxy(proxyURL string) string {
	if proxyURL == "" {
		return ""
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return "(invalid)"
	}
	if parsed.User != nil {
		parsed.User = url.UserPassword("redacted", "redacted")
	}
	return parsed.String()
}

func readChatStream(r io.Reader, start time.Time, onDelta func(string)) (string, *streamStats, error) {
	var b strings.Builder
	stats := &streamStats{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		nowMS := time.Since(start).Milliseconds()
		if stats.EventCount == 0 {
			stats.FirstEventMS = nowMS
		}
		stats.EventCount++
		var chunk chatStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		for _, choice := range chunk.Choices {
			if stats.ChoiceCount == 0 {
				stats.FirstChoiceMS = nowMS
			}
			stats.ChoiceCount++
			if choice.Delta.ReasoningContent != "" {
				stats.ReasoningCount++
			}
			delta := choice.Delta.Content
			if delta == "" {
				stats.EmptyDeltaCount++
				continue
			}
			if stats.DeltaCount == 0 {
				stats.FirstDeltaMS = nowMS
			}
			stats.LastDeltaMS = nowMS
			stats.DeltaCount++
			b.WriteString(delta)
			onDelta(delta)
		}
	}
	if err := scanner.Err(); err != nil {
		return b.String(), stats, err
	}
	content := strings.TrimSpace(b.String())
	if content == "" {
		return "", stats, fmt.Errorf("llm stream content was empty")
	}
	return content, stats, nil
}

type chatRequest struct {
	Model       string          `json:"model"`
	Messages    []chatMessage   `json:"messages"`
	Temperature float64         `json:"temperature,omitempty"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
	Stream      bool            `json:"stream,omitempty"`
	Thinking    *thinkingConfig `json:"thinking,omitempty"`
}

type thinkingConfig struct {
	Type string `json:"type"`
}

type chatMessage struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

type chatStreamChunk struct {
	Choices []struct {
		Delta chatMessage `json:"delta"`
	} `json:"choices"`
}
