package llm

import "context"

type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type Client interface {
	Chat(ctx context.Context, msgs []ChatMessage) (string, error)
	ChatJSON(ctx context.Context, msgs []ChatMessage, out any) error
	ChatStream(ctx context.Context, msgs []ChatMessage) (<-chan string, <-chan error)
}
