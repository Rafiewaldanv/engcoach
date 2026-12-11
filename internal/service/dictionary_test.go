package service

import (
	"context"
	"testing"
)

func TestDictionaryLookupEmptyWord(t *testing.T) {
	svc := &DictionaryService{}
	_, err := svc.Lookup(context.Background(), "   ")
	if err != ErrWordNotFound {
		t.Fatalf("expected ErrWordNotFound for empty/whitespace query, got %v", err)
	}
}
