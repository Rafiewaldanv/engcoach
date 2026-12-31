package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errBadJSON = errors.New("LLM mengembalikan JSON tidak valid")

type openaiClient struct {
	apiKey     string
	baseURL    string
	model      string
	sttModel   string
	httpClient *http.Client
}

func NewOpenAICompat(apiKey, baseURL, model, sttModel string) Client {
	return &openaiClient{
		apiKey:   apiKey,
		baseURL:  strings.TrimRight(baseURL, "/"),
		model:    model,
		sttModel: sttModel,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

type completionRequest struct {
	Model          string          `json:"model"`
	Messages       []ChatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature"`
	Stream         bool            `json:"stream,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type completionResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
}

func (c *openaiClient) Chat(ctx context.Context, msgs []ChatMessage) (string, error) {
	return c.doChat(ctx, msgs, false)
}

func (c *openaiClient) ChatJSON(ctx context.Context, msgs []ChatMessage, out any) error {
	err := c.chatJSONOnce(ctx, msgs, out)
	// Model kadang menghasilkan JSON rusak; satu percobaan ulang hampir selalu cukup.
	if errors.Is(err, errBadJSON) && ctx.Err() == nil {
		err = c.chatJSONOnce(ctx, msgs, out)
	}
	return err
}

func (c *openaiClient) chatJSONOnce(ctx context.Context, msgs []ChatMessage, out any) error {
	raw, err := c.doChat(ctx, msgs, true)
	if err != nil {
		return err
	}

	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "```json")
	cleaned = strings.TrimPrefix(cleaned, "```")
	cleaned = strings.TrimSuffix(cleaned, "```")
	cleaned = strings.TrimSpace(cleaned)

	if err := json.Unmarshal([]byte(cleaned), out); err != nil {
		return fmt.Errorf("%w: %v: raw=%s", errBadJSON, err, cleaned)
	}
	return nil
}

// RateLimitError: jatah permintaan ke penyedia AI habis, per menit atau per hari.
// Pesannya tampil ke pengguna, jadi rincian dari penyedia hanya masuk log.
type RateLimitError struct {
	Wait time.Duration
}

func (e *RateLimitError) Error() string {
	if e.Wait < time.Minute {
		return "Jatah AI sedang penuh. Coba lagi sebentar."
	}
	return fmt.Sprintf("Jatah AI hari ini habis. Coba lagi sekitar %d menit lagi.", int(math.Ceil(e.Wait.Minutes())))
}

func newRateLimitError(resp *http.Response, body []byte) *RateLimitError {
	log.Printf("[llm] 429: %s", body)
	secs, _ := strconv.ParseFloat(resp.Header.Get("Retry-After"), 64)
	return &RateLimitError{Wait: time.Duration(secs*float64(time.Second)) + time.Second}
}

// doChat menunggu sekali bila kena batas token per menit dan jedanya masih wajar.
func (c *openaiClient) doChat(ctx context.Context, msgs []ChatMessage, jsonMode bool) (string, error) {
	out, err := c.doChatOnce(ctx, msgs, jsonMode)
	var limited *RateLimitError
	if errors.As(err, &limited) && limited.Wait <= 45*time.Second {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(limited.Wait):
			return c.doChatOnce(ctx, msgs, jsonMode)
		}
	}
	return out, err
}

func (c *openaiClient) doChatOnce(ctx context.Context, msgs []ChatMessage, jsonMode bool) (string, error) {
	if c.apiKey == "" {
		return "", fmt.Errorf("LLM_API_KEY belum diisi")
	}

	reqBody := completionRequest{
		Model:       c.model,
		Messages:    msgs,
		Temperature: 0.7,
	}
	if jsonMode {
		reqBody.ResponseFormat = &responseFormat{Type: "json_object"}
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("gagal marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("gagal membuat HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request ke LLM gagal: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("gagal membaca response body: %w", err)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		return "", newRateLimitError(resp, bodyBytes)
	}
	if resp.StatusCode >= 400 {
		if bytes.Contains(bodyBytes, []byte("json_validate_failed")) {
			return "", fmt.Errorf("%w: %s", errBadJSON, string(bodyBytes))
		}
		return "", fmt.Errorf("LLM API error (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var parsed completionResponse
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return "", fmt.Errorf("gagal decode response LLM: %w", err)
	}
	if parsed.Error != nil {
		return "", fmt.Errorf("LLM error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("LLM mengembalikan choices kosong")
	}

	return parsed.Choices[0].Message.Content, nil
}

func (c *openaiClient) Transcribe(ctx context.Context, filename string, audio io.Reader) (string, error) {
	if c.apiKey == "" {
		return "", fmt.Errorf("LLM_API_KEY belum diisi")
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filename)
	if err != nil {
		return "", fmt.Errorf("gagal menyiapkan audio: %w", err)
	}
	if _, err := io.Copy(part, audio); err != nil {
		return "", fmt.Errorf("gagal membaca audio: %w", err)
	}
	_ = form.WriteField("model", c.sttModel)
	_ = form.WriteField("language", "en")
	_ = form.WriteField("temperature", "0")
	if err := form.Close(); err != nil {
		return "", fmt.Errorf("gagal menyiapkan audio: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/audio/transcriptions", &body)
	if err != nil {
		return "", fmt.Errorf("gagal membuat request transkripsi: %w", err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request transkripsi gagal: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("gagal membaca hasil transkripsi: %w", err)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", newRateLimitError(resp, raw)
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("transkripsi error (%d): %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("gagal decode transkripsi: %w", err)
	}
	return strings.TrimSpace(parsed.Text), nil
}

func (c *openaiClient) ChatStream(ctx context.Context, msgs []ChatMessage) (<-chan string, <-chan error) {
	outCh := make(chan string, 32)
	errCh := make(chan error, 1)

	go func() {
		defer close(outCh)
		defer close(errCh)

		if c.apiKey == "" {
			errCh <- fmt.Errorf("LLM_API_KEY belum diisi")
			return
		}

		reqBody := completionRequest{
			Model:       c.model,
			Messages:    msgs,
			Temperature: 0.7,
			Stream:      true,
		}

		payload, err := json.Marshal(reqBody)
		if err != nil {
			errCh <- fmt.Errorf("gagal marshal stream request: %w", err)
			return
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			errCh <- fmt.Errorf("gagal membuat stream request: %w", err)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		req.Header.Set("Accept", "text/event-stream")

		streamHTTP := &http.Client{}
		resp, err := streamHTTP.Do(req)
		if err != nil {
			errCh <- fmt.Errorf("koneksi stream gagal: %w", err)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode >= 400 {
			errBody, _ := io.ReadAll(resp.Body)
			if resp.StatusCode == http.StatusTooManyRequests {
				errCh <- newRateLimitError(resp, errBody)
				return
			}
			errCh <- fmt.Errorf("LLM stream error (%d): %s", resp.StatusCode, string(errBody))
			return
		}

		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || !strings.HasPrefix(line, "data:") {
				continue
			}

			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				return
			}

			var chunk streamChunk
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				continue
			}

			if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
				select {
				case <-ctx.Done():
					errCh <- ctx.Err()
					return
				case outCh <- chunk.Choices[0].Delta.Content:
				}
			}
		}

		if err := scanner.Err(); err != nil {
			errCh <- fmt.Errorf("error membaca SSE stream: %w", err)
		}
	}()

	return outCh, errCh
}
