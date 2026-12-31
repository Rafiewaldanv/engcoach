package prompt

import (
	"fmt"
	"strings"
)

func GenerateQuestionsPrompt(examID, section, difficulty string, count int) string {
	examLabel := "IELTS Academic"
	if strings.Contains(strings.ToLower(examID), "toefl") {
		examLabel = "TOEFL iBT"
	}

	sectionSpec := ""
	switch strings.ToLower(strings.TrimSpace(section)) {
	case "grammar":
		sectionSpec = "Test complex academic grammar (conditionals, inversion, relative clauses, subjunctive, or tense accuracy) in a single crisp sentence completion."
	case "vocab", "vocabulary":
		sectionSpec = "Test high-frequency academic vocabulary, collocations, or nuanced lexical precision in context."
	case "reading":
		sectionSpec = "Include a concise 3–4 sentence academic passage (70–95 words) followed by a comprehension/inference question."
	case "listening":
		sectionSpec = "Include a realistic short academic lecture or campus dialogue transcript (65–90 words) as the audio script, followed by a comprehension question."
	default:
		sectionSpec = "Test academic English proficiency."
	}

	return fmt.Sprintf(`You are an official %s test item writer.
Generate %d different adaptive diagnostic multiple-choice questions. Vary the topics and the position of the correct option.
- Exam: %s
- Section: %s
- Difficulty: %s (calibrate vocabulary & syntactic complexity strictly to %s level)
- Instruction: %s

Return ONLY valid strict JSON with this exact schema (no markdown fences, no commentary):
{"questions": [{
  "passage": "Optional short reading passage or listening audio transcript (empty string for grammar/vocab)",
  "question": "Clear question stem",
  "options": [
    "Option A text",
    "Option B text",
    "Option C text",
    "Option D text"
  ],
  "correct_index": 1,
  "explanation": "Concise 1-sentence explanation why this option is correct"
}]}`, examLabel, count, examLabel, section, difficulty, difficulty, sectionSpec)
}

func EstimateBandPrompt(answersSummary string) string {
	return fmt.Sprintf(`You are a senior IELTS & TOEFL psychometrician and examiner.
Analyze the candidate's 20-item adaptive placement test performance below and estimate their overall proficiency band and skill breakdown.

Scoring rules:
- For IELTS: band scale is 0.0 to 9.0 (in 0.5 increments).
- For TOEFL: score scale is 0 to 120 (map appropriately if exam is toefl_ibt, otherwise 0.0 to 9.0 IELTS band).
- Weight harder questions higher than easy questions.
- Return radar/weakness scores on a 0 to 100 percentage mastery scale for each of the 4 tested skills: grammar, vocabulary, reading, listening.

Return ONLY valid strict JSON with this exact schema (no markdown fences, no commentary):
{
  "estimated_band": 6.5,
  "cefr_level": "B2",
  "weakness_map": {
    "grammar": 72,
    "vocabulary": 64,
    "reading": 78,
    "listening": 60
  },
  "summary": "2 kalimat singkat dalam bahasa Indonesia yang mudah: apa yang sudah bagus dan apa yang paling perlu dilatih. Sapa dengan kamu",
  "recommended_target": 7.5,
  "recommended_weeks": 8
}

Candidate Diagnostic Telemetry:
%s`, answersSummary)
}

func GenerateStudyPlanPrompt(examID string, targetBand float64, weeks int, weaknessSummary string) string {
	examLabel := "IELTS Academic"
	if strings.Contains(strings.ToLower(examID), "toefl") {
		examLabel = "TOEFL iBT"
	}

	return fmt.Sprintf(`You are an expert %s study coach.
Create a personalized %d-week structured study plan to reach target band %.1f, prioritizing the candidate's weakest diagnostic areas first.

Return ONLY valid strict JSON with this exact schema (no markdown fences, no commentary):
{
  "title": "Rencana %d minggu %s menuju %.1f",
  "focus_summary": "1 sampai 2 kalimat dalam bahasa Indonesia yang mudah: apa yang dilatih lebih dulu dan kenapa. Sapa dengan kamu",
  "weeks": [
    {
      "week": 1,
      "theme": "Dasar grammar dan kosakata penting",
      "days": [
        {
          "day": 1,
          "title": "Bahas kesalahan tes dan kalimat majemuk",
          "skill": "grammar",
          "duration_min": 35,
          "action_url": "/exam/placement",
          "tasks": [
            "Tulis ulang 5 jawaban tes yang salah menjadi benar",
            "Latih conditional dan relative clause selama 15 menit"
          ]
        }
      ]
    }
  ]
}

Rules:
- Generate all %d weeks, with 5 structured study days per week (Day 1 to Day 5).
- Use valid EngCoach action_url values where relevant: "/exam/writing", "/exam/speaking/2", "/daily", "/dictionary", or "/exam".
- Keep task descriptions concise, concrete, and actionable.
- Write every theme, title, and task in simple Indonesian (Bahasa Indonesia). Keep grammar terms such as "past tense" in English.

Candidate Weakness Profile:
%s`, examLabel, weeks, targetBand, weeks, examLabel, targetBand, weeks, weaknessSummary)
}
