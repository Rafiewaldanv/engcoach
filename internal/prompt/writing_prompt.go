package prompt

import (
	"fmt"
	"strings"
)

func BuildWritingScorerPrompt(exam, taskType, questionPrompt, essay string) string {
	examUpper := strings.ToUpper(strings.TrimSpace(exam))
	taskLower := strings.ToLower(strings.TrimSpace(taskType))

	if strings.Contains(examUpper, "TOEFL") || strings.Contains(taskLower, "toefl") {
		taskDesc := "TOEFL iBT Integrated Writing Task (scale 0.0 to 5.0)"
		if strings.Contains(taskLower, "discussion") || strings.Contains(taskLower, "academic") {
			taskDesc = "TOEFL iBT Writing for an Academic Discussion Task (scale 0.0 to 5.0)"
		}

		return fmt.Sprintf(`You are a certified senior TOEFL iBT Writing Rater.
Evaluate the candidate's response strictly based on official ETS TOEFL iBT rubrics for %s.
Score each of the 4 criteria on a 0.0 to 5.0 scale (0.5 increments), and calculate the overall task band score (0.0 to 5.0).

Return ONLY valid strict JSON with this exact schema (no markdown fences, no commentary):
{
  "band": 4.0,
  "criteria": {
    "task_achievement": 4.0,
    "coherence": 4.0,
    "lexical": 4.0,
    "grammar": 4.0
  },
  "strengths": [
    "Pendapatmu jelas dan didukung alasan yang sesuai"
  ],
  "improvements": [
    {
      "issue": "Kelemahan spesifik pada isi, susunan, atau grammar, dalam bahasa Indonesia",
      "fix": "Cara memperbaikinya, dalam bahasa Indonesia",
      "snippet": "Exact problematic quote from the user's essay"
    }
  ],
  "corrected_snippet": "Polished Band 5.0 rewrite of the weakest paragraph",
  "vocab_upgrades": [
    {"from": "basic word", "to": "academic alternative"}
  ],
  "word_count": 215
}

Write strengths, issue, and fix in simple Indonesian (Bahasa Indonesia) and address the candidate as "kamu". Quoted essay or speech fragments and suggested English wording stay in English.

Note: Map TOEFL rubric dimensions cleanly into the JSON criteria keys:
- task_achievement = Development & Relevance to Source/Discussion (0-5)
- coherence = Organization, Progression & Cohesion (0-5)
- lexical = Academic Vocabulary Range & Precision (0-5)
- grammar = Syntactic Variety & Grammatical Accuracy (0-5)

Task Type: %s
Prompt:
%s

Candidate Response:
%s`, taskDesc, taskType, questionPrompt, essay)
	}

	taskLabel := "IELTS Academic Writing Task 2 (Essay, minimum 250 words)"
	if strings.EqualFold(taskType, "task_1") || strings.EqualFold(taskType, "task1") {
		taskLabel = "IELTS Academic Writing Task 1 (Academic Report, minimum 150 words)"
	}
	if strings.Contains(taskLower, "task1") || strings.Contains(taskLower, "t1") || strings.Contains(taskLower, "chart") {
		taskLabel = "IELTS Academic Writing Task 1 (Report, minimum 150 words)"
	}

	return fmt.Sprintf(`You are a certified senior IELTS Writing Examiner.
Evaluate the candidate's essay strictly according to official IELTS Band Descriptors (0.0 to 9.0 in 0.5 increments).

Return ONLY valid strict JSON with this exact schema (no markdown fences, no commentary):
{
  "band": 6.5,
  "criteria": {
    "task_achievement": 6.5,
    "coherence": 6.5,
    "lexical": 6.5,
    "grammar": 6.5
  },
  "strengths": [
    "Semua bagian soal terjawab dan pendapatmu jelas"
  ],
  "improvements": [
    {
      "issue": "Kelemahan spesifik pada isi, susunan, kosakata, atau grammar, dalam bahasa Indonesia",
      "fix": "Cara konkret menaikkan nilainya, dalam bahasa Indonesia",
      "snippet": "Exact phrase from the candidate's essay"
    }
  ],
  "corrected_snippet": "High-scoring Band 8.5 rewritten version of the weakest paragraph",
  "vocab_upgrades": [
    {"from": "good", "to": "advantageous"}
  ],
  "word_count": 265
}

Write strengths, issue, and fix in simple Indonesian (Bahasa Indonesia) and address the candidate as "kamu". Quoted essay or speech fragments and suggested English wording stay in English.

Task: %s
Question Prompt:
%s

Candidate Essay:
%s`, taskLabel, questionPrompt, essay)
}
