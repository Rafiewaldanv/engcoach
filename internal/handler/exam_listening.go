package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

func GetListeningQuestions(c echo.Context) error {
	return respondExamQuestionsBySkill(c, "listening")
}

func StartPlacementDiagnostic(c echo.Context) error {
	questions := []map[string]interface{}{
		{
			"id":            1,
			"section":       "Grammar · Future Perfect",
			"question":      "1. By the time the international conference begins tomorrow morning, the research team _____ all the presentation slides.",
			"options":       []string{"A. will have finalized", "B. finalized", "C. has finalizing", "D. will finalizing"},
			"correct_index": 0,
			"explanation":   "Future Perfect ('will have + V3') digunakan untuk menyatakan aksi yang sudah selesai sebelum titik waktu tertentu di masa depan.",
		},
		{
			"id":            2,
			"section":       "Grammar · Inverted Third Conditional",
			"question":      "2. Had the engineering team anticipated the traffic spike earlier, they _____ additional server capacity.",
			"options":       []string{"A. will provision", "B. would have provisioned", "C. provisioned", "D. had provisioned"},
			"correct_index": 1,
			"explanation":   "Kalimat pengandaian tipe 3 terbalik ('Had + S + V3') berpasangan dengan 'would have + V3' pada klausa utama.",
		},
		{
			"id":            3,
			"section":       "Academic Vocabulary · Lexical Precision",
			"question":      "3. Longitudinal studies demonstrate a _____ correlation between spaced vocabulary review and long-term retention.",
			"options":       []string{"A. substantial", "B. fragile", "C. reluctant", "D. arbitrary"},
			"correct_index": 0,
			"explanation":   "'Substantial correlation' merupakan kolokasi akademik untuk hubungan statistik yang kuat dan signifikan.",
		},
		{
			"id":            4,
			"section":       "Grammar · Subject-Verb Agreement",
			"question":      "4. Neither the primary moisture sensor nor the backup relay modules _____ functioning properly during the stress test.",
			"options":       []string{"A. was", "B. were", "C. has been", "D. is"},
			"correct_index": 1,
			"explanation":   "Pada struktur 'Neither... nor...', kata kerja mengikuti subjek terdekat ('backup relay modules' jamak), sehingga menggunakan 'were'.",
		},
		{
			"id":            5,
			"section":       "Reading Inference · Academic Register",
			"question":      "5. 'While closed-loop hydroponics slashes water usage by 90%, electricity costs remain a bottleneck.' What can be inferred?",
			"options":       []string{"A. Hydroponics uses no electricity", "B. Water efficiency alone does not guarantee low operating costs", "C. Open-field farming uses less water", "D. Electricity is free for urban farms"},
			"correct_index": 1,
			"explanation":   "Kata 'While' menunjukkan kontras: meskipun hemat air, biaya listrik tetap menjadi kendala operasional.",
		},
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":     "ok",
		"session_id": "placement_diag_01",
		"redirect":   "/exam/placement",
		"message":    "Diagnostic placement test loaded.",
		"questions":  questions,
	})
}
