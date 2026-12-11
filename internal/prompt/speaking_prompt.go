package prompt

import (
	"fmt"
	"strings"
)

func BuildSpeakingScorerPrompt(exam, part, question, transcript string, durationSec int, wpm float64, fillerCount int) string {
	examLabel := "IELTS Speaking"
	scaleNote := "0.0 to 9.0 (in 0.5 increments)"
	if strings.Contains(strings.ToLower(exam), "toefl") {
		examLabel = "TOEFL iBT Speaking"
		scaleNote = "0.0 to 4.0 (in 0.5 increments)"
	}

	return fmt.Sprintf(`You are a certified senior %s Examiner.
Evaluate the candidate's spoken response transcript based on official rubric criteria (%s).
Take into account the speech telemetry provided below:
- Part: %s
- Speaking Duration: %d seconds
- Speech Rate: %.1f WPM (optimal IELTS conversational pace is ~120-160 WPM)
- Detected Hesitation/Filler Count ("uh", "um", "like", "you know", "actually", "basically"): %d

Return ONLY valid strict JSON matching this exact schema (no markdown fences, no extra text):
{
  "band": 6.5,
  "criteria": {
    "fluency_coherence": 6.5,
    "lexical": 7.0,
    "grammar": 6.0,
    "pronunciation": 7.0
  },
  "strengths": [
    "Natural topic development with clear personal examples"
  ],
  "improvements": [
    "Reduce hesitation markers ('uh', 'um') when transitioning between ideas",
    "Use more complex subordinate clauses for higher grammatical range"
  ],
  "sample_better_answer": "A Band 8.5 natural spoken rewrite of the candidate's answer that preserves their core ideas while elevating vocabulary and fluency.",
  "vocab_suggestions": [
    "tucked away (instead of located near)",
    "unwind (instead of relax/recharge)"
  ]
}

Note on pronunciation criterion: Infer intelligibility, phrasing rhythm, and word-choice clarity from transcript coherence, sentence boundaries, and hesitation density.

Question / Cue Card:
%s

Candidate Transcript:
%s`, examLabel, scaleNote, part, durationSec, wpm, fillerCount, question, transcript)
}
