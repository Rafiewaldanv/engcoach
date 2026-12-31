package llm

import (
	"context"
	"io"
)

type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type Client interface {
	Chat(ctx context.Context, msgs []ChatMessage) (string, error)
	ChatJSON(ctx context.Context, msgs []ChatMessage, out any) error
	// Transcribe mengubah rekaman suara bahasa Inggris menjadi teks.
	Transcribe(ctx context.Context, filename string, audio io.Reader) (string, error)
	ChatStream(ctx context.Context, msgs []ChatMessage) (<-chan string, <-chan error)
}
