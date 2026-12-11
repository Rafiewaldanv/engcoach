package llm

import "os"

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

	return NewOpenAICompat(apiKey, baseURL, model)
}
