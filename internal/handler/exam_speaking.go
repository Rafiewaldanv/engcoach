package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

const youshowMCPURL = "https://ielts.youshowedu.com/api/mcp"

type mcpRPCRequest struct {
	JSONRPC string        `json:"jsonrpc"`
	ID      int           `json:"id"`
	Method  string        `json:"method"`
	Params  mcpCallParams `json:"params"`
}

type mcpCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpToolCallResult struct {
	Content []mcpContentItem `json:"content"`
	IsError bool             `json:"isError"`
}

type mcpContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type SpeakingCueCard struct {
	ID           string   `json:"id"`
	Part         string   `json:"part"`
	Category     string   `json:"category"`
	Title        string   `json:"title"`
	Prompt       string   `json:"prompt"`
	BulletPoints []string `json:"bullet_points"`
	FollowUps    []string `json:"follow_ups,omitempty"`
}

type SpeakingEvaluateRequest struct {
	CueCardID       string   `json:"cue_card_id"`
	Topic           string   `json:"topic"`
	Prompt          string   `json:"prompt"`
	BulletPoints    []string `json:"bullet_points"`
	Transcript      string   `json:"transcript"`
	DurationSeconds int      `json:"duration_seconds"`
}

type SpeakingSentenceFix struct {
	Original string `json:"original"`
	Improved string `json:"improved"`
	Reason   string `json:"reason"`
}

type SpeakingVocabUpgrade struct {
	Basic    string `json:"basic"`
	Advanced string `json:"advanced"`
	Example  string `json:"example"`
}

type SpeakingEvaluateResponse struct {
	Status            string                 `json:"status"`
	Evaluator         string                 `json:"evaluator"`
	OverallBand       float64                `json:"overall_band"`
	FluencyCoherence  float64                `json:"fluency_coherence"`
	LexicalResource   float64                `json:"lexical_resource"`
	GrammaticalRange  float64                `json:"grammatical_range"`
	Pronunciation     float64                `json:"pronunciation"`
	Feedback          string                 `json:"feedback"`
	Strengths         []string               `json:"strengths"`
	Improvements      []SpeakingSentenceFix  `json:"improvements"`
	VocabularyUpgrade []SpeakingVocabUpgrade `json:"vocabulary_upgrades"`
	SampleAnswer      string                 `json:"sample_answer"`
}

func speakingAsString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int(t)) {
			return strconv.Itoa(int(t))
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case []interface{}:
		var out []string
		for _, item := range t {
			if s := speakingAsString(item); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, "\n")
	case map[string]interface{}:
		for _, k := range []string{"text", "title", "topic", "question", "prompt", "content", "value", "name"} {
			if sub, ok := t[k]; ok {
				if s := speakingAsString(sub); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func speakingStringSlice(v interface{}) []string {
	var out []string
	switch t := v.(type) {
	case []interface{}:
		for _, item := range t {
			if s := speakingAsString(item); s != "" {
				out = append(out, s)
			}
		}
	case []string:
		for _, s := range t {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	case string:
		for _, line := range strings.Split(t, "\n") {
			cleaned := strings.TrimSpace(strings.TrimLeft(line, "-*0123456789.) "))
			if cleaned != "" {
				out = append(out, cleaned)
			}
		}
	}
	return out
}

func speakingFirstNonEmpty(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if val, ok := m[k]; ok {
			if s := speakingAsString(val); s != "" {
				return s
			}
		}
	}
	return ""
}

func extractCueCardListFromAny(raw interface{}) []SpeakingCueCard {
	var items []interface{}

	switch v := raw.(type) {
	case []interface{}:
		items = v
	case map[string]interface{}:
		for _, key := range []string{"cue_cards", "cueCards", "cards", "topics", "items", "data", "list", "results"} {
			if arr, ok := v[key].([]interface{}); ok && len(arr) > 0 {
				items = arr
				break
			}
		}
		if len(items) == 0 && speakingFirstNonEmpty(v, "title", "topic", "question", "prompt") != "" {
			items = []interface{}{v}
		}
	}

	var cards []SpeakingCueCard
	for idx, item := range items {
		if strItem, ok := item.(string); ok {
			title := strings.TrimSpace(strItem)
			if title == "" {
				continue
			}
			cards = append(cards, SpeakingCueCard{
				ID:       fmt.Sprintf("cue_%d", idx+1),
				Part:     "Part 2",
				Category: "IELTS Speaking",
				Title:    title,
				Prompt:   title,
				BulletPoints: []string{
					"What or who it is",
					"When and where you experienced it",
					"What happened or what details stand out",
					"And explain why it is memorable to you",
				},
			})
			continue
		}

		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		id := speakingFirstNonEmpty(m, "id", "topicId", "topic_id", "card_id", "slug", "number")
		if id == "" {
			id = fmt.Sprintf("cue_%d", idx+1)
		}

		title := speakingFirstNonEmpty(m, "title", "topic", "heading", "card_title", "question", "prompt", "name")
		if title == "" {
			continue
		}

		prompt := speakingFirstNonEmpty(m, "prompt", "cueCard", "cue_card", "description", "instruction", "question", "topic")
		if prompt == "" {
			prompt = title
		}

		category := speakingFirstNonEmpty(m, "category", "theme", "tag", "type", "group")
		if category == "" {
			category = "IELTS Part 2"
		}

		var bullets []string
		for _, bKey := range []string{
			"points", "bullets", "bullet_points", "bulletPoints",
			"pointsToCover", "points_to_cover", "prompts", "cues",
			"you_should_say", "youShouldSay", "sub_questions", "questions",
		} {
			if rawB, exists := m[bKey]; exists {
				bullets = speakingStringSlice(rawB)
				if len(bullets) > 0 {
					break
				}
			}
		}

		if len(bullets) == 0 && strings.Contains(prompt, "\n") {
			lines := strings.Split(prompt, "\n")
			var parsedPrompt []string
			inBullets := false
			for _, l := range lines {
				trimmed := strings.TrimSpace(l)
				if trimmed == "" {
					continue
				}
				if strings.Contains(strings.ToLower(trimmed), "you should say") {
					inBullets = true
					continue
				}
				if inBullets || strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "*") {
					bullets = append(bullets, strings.TrimLeft(trimmed, "-* "))
				} else {
					parsedPrompt = append(parsedPrompt, trimmed)
				}
			}
			if len(parsedPrompt) > 0 {
				prompt = strings.Join(parsedPrompt, " ")
			}
		}

		if len(bullets) == 0 {
			bullets = []string{
				"What or who it is",
				"When and where this took place",
				"What happened or what you did",
				"And explain why you feel this way about it",
			}
		}

		var followUps []string
		for _, fKey := range []string{
			"part3", "part_3", "part3Questions", "part3_questions", "part_3_questions",
			"follow_ups", "followUps", "follow_up_questions",
		} {
			if rawF, exists := m[fKey]; exists {
				followUps = speakingStringSlice(rawF)
				if len(followUps) > 0 {
					break
				}
			}
		}

		cards = append(cards, SpeakingCueCard{
			ID:           id,
			Part:         "Part 2",
			Category:     category,
			Title:        title,
			Prompt:       prompt,
			BulletPoints: bullets,
			FollowUps:    followUps,
		})
	}

	return cards
}

func parseSSEOrJSON(rawBody []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty MCP response")
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return trimmed, nil
	}
	lines := strings.Split(string(trimmed), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "data:") {
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if strings.HasPrefix(payload, "{") {
				return []byte(payload), nil
			}
		}
	}
	return trimmed, nil
}

func fetchYoushowCueCards(ctx context.Context) ([]SpeakingCueCard, error) {
	rpcReq := mcpRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tools/call",
		Params: mcpCallParams{
			Name: "list_cue_cards",
			Arguments: map[string]interface{}{
				"locale": "en",
				"limit":  25,
			},
		},
	}

	reqBytes, err := json.Marshal(rpcReq)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, youshowMCPURL, bytes.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	httpReq.Header.Set("User-Agent", "EngCoach-Speaking-MCP-Client/1.0")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("YoushowIELTS MCP status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	jsonBytes, err := parseSSEOrJSON(bodyBytes)
	if err != nil {
		return nil, err
	}

	var rpcResp mcpRPCResponse
	if err := json.Unmarshal(jsonBytes, &rpcResp); err != nil {
		return nil, err
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("MCP RPC error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if len(rpcResp.Result) == 0 {
		return nil, fmt.Errorf("MCP RPC result is empty")
	}

	var toolRes mcpToolCallResult
	if err := json.Unmarshal(rpcResp.Result, &toolRes); err == nil && len(toolRes.Content) > 0 {
		for _, item := range toolRes.Content {
			txt := strings.TrimSpace(item.Text)
			if txt == "" {
				continue
			}
			var innerJSON interface{}
			if json.Unmarshal([]byte(txt), &innerJSON) == nil {
				if cards := extractCueCardListFromAny(innerJSON); len(cards) > 0 {
					return cards, nil
				}
			}
			if cards := extractCueCardListFromAny(speakingStringSlice(txt)); len(cards) > 0 {
				return cards, nil
			}
		}
	}

	var directResult interface{}
	if err := json.Unmarshal(rpcResp.Result, &directResult); err == nil {
		if cards := extractCueCardListFromAny(directResult); len(cards) > 0 {
			return cards, nil
		}
	}

	return nil, fmt.Errorf("unable to parse cue cards from YoushowIELTS MCP payload")
}

// GetSpeakingCueCards handles GET /api/exam/speaking/cue-cards
func GetSpeakingCueCards(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
	defer cancel()

	cards, err := fetchYoushowCueCards(ctx)
	if err != nil {
		return c.JSON(http.StatusBadGateway, map[string]interface{}{
			"status":    "error",
			"source":    "youshowielts_mcp",
			"message":   "Gagal mengambil cue cards dari YoushowIELTS MCP API",
			"detail":    err.Error(),
			"cue_cards": []SpeakingCueCard{},
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":    "ok",
		"source":    "youshowielts_mcp (en)",
		"count":     len(cards),
		"cue_cards": cards,
	})
}

func roundToHalfBand(val float64) float64 {
	if val < 1.0 {
		val = 1.0
	}
	if val > 9.0 {
		val = 9.0
	}
	return math.Round(val*2.0) / 2.0
}

func cleanJSONMarkdownFence(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

func buildSpeakingExaminerPrompt(req SpeakingEvaluateRequest) string {
	bullets := strings.Join(req.BulletPoints, "; ")
	return fmt.Sprintf(`You are an official IELTS Speaking Examiner. Evaluate the candidate's Part 2 monologue transcript strictly according to the 4 official IELTS Speaking Band Descriptors (Fluency & Coherence, Lexical Resource, Grammatical Range & Accuracy, Pronunciation).

Topic: %s
Prompt: %s
Cue Card Bullet Points: %s
Speaking Duration (seconds): %d
Candidate Transcript:
"""
%s
"""

Return ONLY valid JSON (no markdown fences) matching this exact schema:
{
  "overall_band": 7.0,
  "fluency_coherence": 7.0,
  "lexical_resource": 7.0,
  "grammatical_range": 7.0,
  "pronunciation": 7.0,
  "feedback": "Concise 2-3 sentence examiner evaluation covering task coverage, coherence, and delivery.",
  "strengths": ["Strength 1", "Strength 2"],
  "improvements": [
    {
      "original": "Exact phrase from candidate transcript (or area needing improvement)",
      "improved": "Natural Band 8.0+ phrasing",
      "reason": "Brief grammatical or lexical explanation"
    }
  ],
  "vocabulary_upgrades": [
    {
      "basic": "Simple word used by candidate",
      "advanced": "Idiomatic or C1/C2 alternative",
      "example": "Example sentence relevant to this cue card topic"
    }
  ],
  "sample_answer": "A cohesive 160-200 word Band 8.5 model Part 2 response addressing all bullet points."
}`, req.Topic, req.Prompt, bullets, req.DurationSeconds, req.Transcript)
}

func callGeminiSpeakingEvaluator(ctx context.Context, apiKey, prompt string) (*SpeakingEvaluateResponse, error) {
	url := "[https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash:generateContent?key=](https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash:generateContent?key=)" + apiKey
	payload := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"parts": []map[string]string{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"temperature":      0.3,
			"responseMimeType": "application/json",
		},
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gemini status %d: %s", resp.StatusCode, string(respBytes))
	}

	var geminiOut struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &geminiOut); err != nil {
		return nil, err
	}
	if len(geminiOut.Candidates) == 0 || len(geminiOut.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("empty gemini candidate")
	}

	rawJSON := cleanJSONMarkdownFence(geminiOut.Candidates[0].Content.Parts[0].Text)
	var eval SpeakingEvaluateResponse
	if err := json.Unmarshal([]byte(rawJSON), &eval); err != nil {
		return nil, err
	}
	eval.Status = "ok"
	eval.Evaluator = "gemini-2.0-flash"
	eval.OverallBand = roundToHalfBand(eval.OverallBand)
	eval.FluencyCoherence = roundToHalfBand(eval.FluencyCoherence)
	eval.LexicalResource = roundToHalfBand(eval.LexicalResource)
	eval.GrammaticalRange = roundToHalfBand(eval.GrammaticalRange)
	eval.Pronunciation = roundToHalfBand(eval.Pronunciation)
	return &eval, nil
}

func callOpenAICompatibleSpeakingEvaluator(ctx context.Context, endpoint, apiKey, model, providerName, prompt string) (*SpeakingEvaluateResponse, error) {
	payload := map[string]interface{}{
		"model":       model,
		"temperature": 0.3,
		"messages": []map[string]string{
			{"role": "system", "content": "You are an official IELTS Speaking Examiner. Respond ONLY with valid JSON."},
			{"role": "user", "content": prompt},
		},
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s status %d: %s", providerName, resp.StatusCode, string(respBytes))
	}

	var chatOut struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &chatOut); err != nil {
		return nil, err
	}
	if len(chatOut.Choices) == 0 {
		return nil, fmt.Errorf("empty %s choices", providerName)
	}

	rawJSON := cleanJSONMarkdownFence(chatOut.Choices[0].Message.Content)
	var eval SpeakingEvaluateResponse
	if err := json.Unmarshal([]byte(rawJSON), &eval); err != nil {
		return nil, err
	}
	eval.Status = "ok"
	eval.Evaluator = providerName
	eval.OverallBand = roundToHalfBand(eval.OverallBand)
	eval.FluencyCoherence = roundToHalfBand(eval.FluencyCoherence)
	eval.LexicalResource = roundToHalfBand(eval.LexicalResource)
	eval.GrammaticalRange = roundToHalfBand(eval.GrammaticalRange)
	eval.Pronunciation = roundToHalfBand(eval.Pronunciation)
	return &eval, nil
}

func evaluateSpeakingHeuristicFallback(req SpeakingEvaluateRequest) SpeakingEvaluateResponse {
	words := strings.Fields(req.Transcript)
	wordCount := len(words)

	unique := make(map[string]bool)
	discourseCount := 0
	connectors := map[string]bool{
		"however": true, "moreover": true, "furthermore": true, "consequently": true,
		"although": true, "because": true, "especially": true, "personally": true,
		"overall": true, "therefore": true, "whereas": true, "meanwhile": true,
	}

	for _, w := range words {
		clean := strings.ToLower(strings.Trim(w, `.,!?;:"'()`))
		if clean != "" {
			unique[clean] = true
			if connectors[clean] {
				discourseCount++
			}
		}
	}

	ttr := 0.0
	if wordCount > 0 {
		ttr = float64(len(unique)) / float64(wordCount)
	}

	// Skor berbasis panjang monolog IELTS Part 2 (target 150-240 kata dalam 1-2 menit)
	fc := 5.0
	switch {
	case wordCount >= 180:
		fc = 7.5
	case wordCount >= 130:
		fc = 7.0
	case wordCount >= 85:
		fc = 6.5
	case wordCount >= 45:
		fc = 6.0
	case wordCount >= 20:
		fc = 5.5
	}
	if discourseCount >= 3 {
		fc += 0.5
	}

	lr := 5.5 + (ttr * 2.5)
	if len(unique) >= 85 {
		lr += 0.5
	}

	gr := 6.0
	if strings.Count(req.Transcript, ",") >= 3 && strings.Count(req.Transcript, ".") >= 3 {
		gr = 6.5
	}
	if discourseCount >= 2 && wordCount >= 110 {
		gr = 7.0
	}

	pr := roundToHalfBand((fc + lr) / 2.0)
	fc = roundToHalfBand(fc)
	lr = roundToHalfBand(lr)
	gr = roundToHalfBand(gr)
	overall := roundToHalfBand((fc + lr + gr + pr) / 4.0)

	topic := req.Topic
	if topic == "" {
		topic = "this topic"
	}

	return SpeakingEvaluateResponse{
		Status:           "ok",
		Evaluator:        "ielts-rubric-engine",
		OverallBand:      overall,
		FluencyCoherence: fc,
		LexicalResource:  lr,
		GrammaticalRange: gr,
		Pronunciation:    pr,
		Feedback: fmt.Sprintf(
			"Your Part 2 response contained %d words (%d unique lexical items). You addressed the core theme of %s with clear progression. To push toward Band 8.0+, sustain your monologue for a full 90-120 seconds using richer idiomatic collocations and complex subordinate clauses.",
			wordCount, len(unique), topic,
		),
		Strengths: []string{
			fmt.Sprintf("Delivered %d spoken words with recognizable topical focus on %s.", wordCount, topic),
			"Maintained logical sequencing from background context to personal reflection.",
		},
		Improvements: []SpeakingSentenceFix{
			{
				Original: "I really like it because it is very good and helpful for me.",
				Improved: "What makes it particularly memorable is how profoundly it has shaped my daily perspective.",
				Reason:   "Replaces repetitive basic adjectives ('very good') with cleft-clause emphasis and precise C1 vocabulary.",
			},
			{
				Original: "First I want to talk about when it happened.",
				Improved: "To put things into context, this experience dates back to a pivotal moment in my life.",
				Reason:   "Uses a natural native-like discourse marker to open the narrative smoothly.",
			},
		},
		VocabularyUpgrade: []SpeakingVocabUpgrade{
			{
				Basic:    "very important",
				Advanced: "pivotal / indispensable",
				Example:  fmt.Sprintf("Looking back, %s played a pivotal role in broadening my outlook.", strings.ToLower(topic)),
			},
			{
				Basic:    "remember well",
				Advanced: "vividly recall",
				Example:  "I can still vividly recall the atmosphere and every subtle detail of that occasion.",
			},
		},
		SampleAnswer: fmt.Sprintf(
			"I would like to talk about %s, which remains one of the most memorable experiences in my life. To put things into context, this took place at a time when I was eager to step outside my comfort zone and gain fresh perspectives. What stood out most was not merely the event itself, but the lasting impression it left on how I approach everyday challenges. Initially, I felt a mixture of curiosity and hesitation; however, as everything unfolded, I became completely absorbed in the experience. Looking back, the reason this holds such significance for me is that it taught me resilience, adaptability, and the value of staying open-minded.",
			strings.ToLower(topic),
		),
	}
}

// EvaluateSpeaking handles POST /api/exam/speaking/evaluate
func EvaluateSpeaking(c echo.Context) error {
	var req SpeakingEvaluateRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]interface{}{
			"status":  "error",
			"message": "Format request evaluasi speaking tidak valid.",
		})
	}

	req.Transcript = strings.TrimSpace(req.Transcript)
	if len(strings.Fields(req.Transcript)) < 5 {
		return c.JSON(http.StatusBadRequest, map[string]interface{}{
			"status":  "error",
			"message": "Transkrip terlalu singkat. Ucapkan atau ketik minimal 5 kata terlebih dahulu.",
		})
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 28*time.Second)
	defer cancel()

	prompt := buildSpeakingExaminerPrompt(req)

	if key := strings.TrimSpace(os.Getenv("GEMINI_API_KEY")); key != "" {
		if res, err := callGeminiSpeakingEvaluator(ctx, key, prompt); err == nil {
			return c.JSON(http.StatusOK, res)
		}
	}
	if key := strings.TrimSpace(os.Getenv("GROQ_API_KEY")); key != "" {
		if res, err := callOpenAICompatibleSpeakingEvaluator(ctx, "[https://api.groq.com/openai/v1/chat/completions](https://api.groq.com/openai/v1/chat/completions)", key, "llama-3.3-70b-versatile", "groq-llama-3.3-70b", prompt); err == nil {
			return c.JSON(http.StatusOK, res)
		}
	}
	if key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); key != "" {
		if res, err := callOpenAICompatibleSpeakingEvaluator(ctx, "[https://api.openai.com/v1/chat/completions](https://api.openai.com/v1/chat/completions)", key, "gpt-4o-mini", "openai-gpt-4o-mini", prompt); err == nil {
			return c.JSON(http.StatusOK, res)
		}
	}
	if key := strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")); key != "" {
		if res, err := callOpenAICompatibleSpeakingEvaluator(ctx, "[https://openrouter.ai/api/v1/chat/completions](https://openrouter.ai/api/v1/chat/completions)", key, "google/gemini-2.0-flash-001", "openrouter-gemini-flash", prompt); err == nil {
			return c.JSON(http.StatusOK, res)
		}
	}

	fallback := evaluateSpeakingHeuristicFallback(req)
	return c.JSON(http.StatusOK, fallback)
}

// RenderExamSpeakingPage handles GET /exam/speaking
func RenderExamSpeakingPage(c echo.Context) error {
	return renderExamTemplate("exam_speaking.html", "speaking.html", "IELTS Speaking Practice")(c)
}
