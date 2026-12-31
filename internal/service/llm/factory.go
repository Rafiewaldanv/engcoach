package llm

import (
	"os"
	"strings"
)

func NewClient() Client {
	apiKey := os.Getenv("LLM_API_KEY")

	baseURL := os.Getenv("LLM_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}

	model := os.Getenv("LLM_MODEL")
	if model == "" {
		model = "gpt-4o-mini"
	}

	sttModel := os.Getenv("LLM_STT_MODEL")
	if sttModel == "" {
		sttModel = "whisper-1"
		if strings.Contains(baseURL, "groq.com") {
			sttModel = "whisper-large-v3-turbo"
		}
	}

	return NewOpenAICompat(apiKey, baseURL, model, sttModel)
}
