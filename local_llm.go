package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// LocalLLMBaseURL is the OpenAI-compatible API of the Local LLM app
	// (~/Code/local-llm). That app picks the model, loads it on the first
	// request and owns the thinking switch; mebot only uses it.
	LocalLLMBaseURL = "http://127.0.0.1:8081/v1"
	// LocalLLMHealthURL answers whenever the Local LLM app is running, even
	// before it has loaded a model.
	LocalLLMHealthURL = "http://127.0.0.1:8081/health"
	// DefaultLocalLLMModel names the model in requests. The server serves
	// whichever model the Local LLM app has chosen and ignores the name, but
	// OpenAI clients require one.
	DefaultLocalLLMModel = "local"
)

// localLLMHTTPClient talks to the local server directly. It deliberately
// bypasses the desktop proxy: proxying a 127.0.0.1 request only adds latency
// and can fail when the proxy is unavailable.
var localLLMHTTPClient = func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{
		Timeout:   10 * time.Minute,
		Transport: transport,
	}
}()

var localLLMHealthClient = func() *http.Client {
	// As with the chat client, a proxy must not stand between the app and
	// a server on this machine: it can add latency, fail, or answer for a
	// server that is already up.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{Timeout: 3 * time.Second, Transport: transport}
}()

type LocalStreamResult struct {
	Answer       string
	FinishReason string
}

type localChatRequest struct {
	Model       string         `json:"model"`
	Messages    []localMessage `json:"messages"`
	Stream      bool           `json:"stream"`
	MaxTokens   int            `json:"max_tokens,omitempty"`
	Temperature float64        `json:"temperature,omitempty"`
}

type localMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type localStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *localAPIError `json:"error"`
}

type localAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Type    string `json:"type"`
}

// BuildSummaryPrompt sends the user's own summary prompt from Settings,
// followed by the one article to summarize. No output rules are added: the
// prompt is entirely the user's to shape.
func BuildSummaryPrompt(instruction string, article Article) string {
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		instruction = DefaultSummaryPrompt
	}

	var sb strings.Builder
	sb.WriteString(instruction)
	sb.WriteString("\n\n")
	if title := strings.TrimSpace(article.Title); title != "" {
		sb.WriteString("Title: ")
		sb.WriteString(title)
		sb.WriteString("\n\n")
	}
	sb.WriteString(strings.TrimSpace(article.FullText))
	sb.WriteString("\n")
	return sb.String()
}

// LocalLLMHealthy reports whether the Local LLM app is accepting requests.
func LocalLLMHealthy() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, LocalLLMHealthURL, nil)
	if err != nil {
		return false
	}
	resp, err := localLLMHealthClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4*1024))
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

// StreamLocalSummary sends one article prompt to the local model and streams
// the summary back. Whether the model thinks first is up to the Local LLM
// app's switch, which overrides any per-request setting.
func StreamLocalSummary(
	ctx context.Context,
	prompt string,
	onText func(string),
) (LocalStreamResult, error) {
	body := localChatRequest{
		Model:       DefaultLocalLLMModel,
		Messages:    []localMessage{{Role: "user", Content: prompt}},
		Stream:      true,
		MaxTokens:   4096,
		Temperature: 0.2,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return LocalStreamResult{}, fmt.Errorf("preparing local AI request: %w", err)
	}

	endpoint := strings.TrimRight(LocalLLMBaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return LocalStreamResult{}, fmt.Errorf("preparing local AI request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := localLLMHTTPClient.Do(req)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return LocalStreamResult{}, ctx.Err()
		}
		return LocalStreamResult{}, fmt.Errorf("could not reach the local AI service. Open the Local LLM app. (%w)", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return LocalStreamResult{}, formatLocalHTTPError(resp.StatusCode, data)
	}

	return parseLocalSSE(resp.Body, onText)
}

func formatLocalHTTPError(status int, body []byte) error {
	var payload struct {
		Error localAPIError `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && strings.TrimSpace(payload.Error.Message) != "" {
		return fmt.Errorf("local AI error (%d): %s", status, payload.Error.Message)
	}

	msg := strings.TrimSpace(string(body))
	if runes := []rune(msg); len(runes) > 300 {
		msg = string(runes[:300]) + "..."
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return fmt.Errorf("local AI error (%d): %s", status, msg)
}

func parseLocalSSE(r io.Reader, onText func(string)) (LocalStreamResult, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var answer strings.Builder
	var finishReason string

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}

		var chunk localStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			// Ignore non-JSON keepalive data rather than failing the stream.
			continue
		}
		if chunk.Error != nil {
			return LocalStreamResult{
				Answer: answer.String(),
			}, fmt.Errorf("local AI error (%d): %s", chunk.Error.Code, chunk.Error.Message)
		}

		for _, choice := range chunk.Choices {
			if choice.FinishReason != "" {
				finishReason = choice.FinishReason
			}
			piece := choice.Delta.Content
			if piece == "" {
				continue
			}
			answer.WriteString(piece)
			if onText != nil {
				onText(piece)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return LocalStreamResult{
			Answer: answer.String(),
		}, fmt.Errorf("reading local AI response: %w", err)
	}

	result := LocalStreamResult{
		Answer:       answer.String(),
		FinishReason: finishReason,
	}
	if strings.TrimSpace(result.Answer) == "" {
		if finishReason != "" {
			return result, fmt.Errorf("local AI returned no summary (finish reason: %s)", finishReason)
		}
		return result, fmt.Errorf("local AI returned an empty response")
	}
	return result, nil
}

// summaryFromAnswer extracts the summary body from the model's single-section
// Markdown response by dropping the leading title heading. Everything after
// it is kept verbatim: long summaries often carry their own subheadings or
// bold lead-ins, which the pasted-summary parser would treat as new sections
// and cut away.
func summaryFromAnswer(answer string) string {
	s := strings.TrimLeft(stripCodeFences(answer), " \t\r\n")
	if strings.HasPrefix(s, "#") {
		nl := strings.IndexByte(s, '\n')
		if nl < 0 {
			return ""
		}
		s = s[nl+1:]
	}
	return strings.TrimSpace(s)
}

// liveSummaryText trims the leading Markdown heading from a partially
// streamed response, so the live preview shows the summary body rather than
// briefly flashing the article title. An incomplete heading shows nothing
// until its newline arrives.
func liveSummaryText(partial string) string {
	s := strings.TrimLeft(partial, " \t\r\n")
	for i := 0; i < 2; i++ {
		if strings.HasPrefix(s, "```") {
			if nl := strings.IndexByte(s, '\n'); nl >= 0 {
				s = strings.TrimLeft(s[nl+1:], " \t\r\n")
				continue
			}
			return ""
		}
		if strings.HasPrefix(s, "#") {
			if nl := strings.IndexByte(s, '\n'); nl >= 0 {
				s = strings.TrimLeft(s[nl+1:], " \t\r\n")
				continue
			}
			return ""
		}
		break
	}
	return s
}

// stripCodeFences removes a wrapping Markdown code fence, which models
// sometimes add even when asked not to.
func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
		lines = lines[1:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func tailRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return "..." + string(runes[len(runes)-n:])
}
