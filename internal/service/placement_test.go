package service

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/username/engcoach/internal/service/llm"
)

// stingyLLM memberi 4 soal pada permintaan pertama tiap bagian, lalu 1 soal.
type stingyLLM struct {
	llm.Client
	calls atomic.Int32
}

func (f *stingyLLM) ChatJSON(_ context.Context, _ []llm.ChatMessage, out any) error {
	const q = `{"question":"q","options":["a","b","c","d"],"correct_index":1}`
	if f.calls.Add(1) <= 4 {
		return json.Unmarshal([]byte(`{"questions":[`+q+`,`+q+`,`+q+`,`+q+`,{"question":"tanpa kunci","options":["a","b","c","d"],"correct_index":9}]}`), out)
	}
	return json.Unmarshal([]byte(`{"questions":[`+q+`]}`), out)
}

func TestStartPlacementFillsMissingQuestions(t *testing.T) {
	s := NewPlacementService(nil, &stingyLLM{}, nil)
	sess, err := s.StartPlacement(context.Background(), 1, "ielts_academic")
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Questions) != 20 {
		t.Fatalf("dapat %d soal", len(sess.Questions))
	}
	for i, q := range sess.Questions {
		if q.Index != i || q.CorrectIndex != 1 {
			t.Errorf("soal %d: %+v", i, q)
		}
	}
}
