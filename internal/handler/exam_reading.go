package handler

import (
	"context"
	"encoding/json"
	"html/template"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/repository"
)

type ExamMCQItem struct {
	ID           int      `json:"id"`
	Question     string   `json:"question"`
	Options      []string `json:"options"`
	CorrectIndex int      `json:"correct_index"`
	Explanation  string   `json:"explanation"`
}

type ExamQuestionPackage struct {
	ID          int64         `json:"id"`
	ExamID      string        `json:"exam_id"`
	Skill       string        `json:"skill"`
	Title       string        `json:"title"`
	PassageText string        `json:"passage_text"`
	AudioURL    *string       `json:"audio_url,omitempty"`
	Questions   []ExamMCQItem `json:"questions"`
}

var sharedExamPool *pgxpool.Pool

func SetExamDBPool(pool *pgxpool.Pool) {
	sharedExamPool = pool
}

func queryExamPackagesFromDB(ctx context.Context, skill, exam string) ([]ExamQuestionPackage, string) {
	if sharedExamPool == nil {
		return nil, "fallback"
	}

	var (
		rows interface {
			Next() bool
			Scan(dest ...any) error
			Close()
		}
		err error
	)

	if skill == "" || skill == "all" {
		rows, err = sharedExamPool.Query(ctx, `
            SELECT id, exam_id, skill, title, passage_text, audio_url, questions
            FROM exam_questions
            WHERE skill IN ('reading', 'listening') AND ($1 = '' OR exam_id = $1)
            ORDER BY id ASC
        `, exam)
	} else {
		rows, err = sharedExamPool.Query(ctx, `
            SELECT id, exam_id, skill, title, passage_text, audio_url, questions
            FROM exam_questions
            WHERE LOWER(skill) = $1 AND ($2 = '' OR exam_id = $2)
            ORDER BY id ASC
        `, strings.ToLower(skill), exam)
	}
	if err != nil {
		log.Printf("[exam_bank] query exam_questions error: %v", err)
		return nil, "fallback"
	}
	defer rows.Close()

	var result []ExamQuestionPackage
	for rows.Next() {
		var pkg ExamQuestionPackage
		var rawQuestions []byte
		if err := rows.Scan(
			&pkg.ID,
			&pkg.ExamID,
			&pkg.Skill,
			&pkg.Title,
			&pkg.PassageText,
			&pkg.AudioURL,
			&rawQuestions,
		); err != nil {
			continue
		}
		_ = json.Unmarshal(rawQuestions, &pkg.Questions)
		if pkg.Questions == nil {
			pkg.Questions = []ExamMCQItem{}
		}
		result = append(result, pkg)
	}

	if len(result) == 0 {
		return nil, "fallback"
	}
	return result, "postgresql"
}

func respondExamQuestionsBySkill(c echo.Context, skill string) error {
	skill = strings.ToLower(strings.TrimSpace(skill))
	if skill == "" {
		skill = "reading"
	}

	ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Second)
	defer cancel()

	packages, source := queryExamPackagesFromDB(ctx, skill, strings.TrimSpace(c.QueryParam("exam")))
	if len(packages) == 0 {
		packages = fallbackExamPackages(skill)
		source = "embedded_seed"
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":   "ok",
		"source":   source,
		"skill":    skill,
		"count":    len(packages),
		"packages": packages,
		"items":    packages,
	})
}

// GetExamQuestions handles GET /api/exam/questions?skill=reading|listening|all
func GetExamQuestions(c echo.Context) error {
	return respondExamQuestionsBySkill(c, c.QueryParam("skill"))
}

type submitExamAttemptRequest struct {
	PackageID   int64 `json:"package_id"`
	Answers     []int `json:"answers"`
	DurationSec int   `json:"duration_sec"`
}

// estimateExamScore memetakan rasio benar ke skala ujian: band 1-9 (IELTS) atau 0-30 (TOEFL).
func estimateExamScore(examID string, correct, total int) float64 {
	if total <= 0 {
		return 0
	}
	ratio := float64(correct) / float64(total)
	if strings.Contains(strings.ToLower(examID), "toefl") {
		return math.Round(ratio * 30)
	}
	return math.Max(1, math.Round(ratio*9*2)/2)
}

// SubmitExamAttempt handles POST /api/exam/attempts: menilai jawaban di server lalu menyimpan skornya.
func SubmitExamAttempt(c echo.Context) error {
	userID := extractUserID(c)
	if userID <= 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
	var req submitExamAttemptRequest
	if err := c.Bind(&req); err != nil || req.PackageID <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "format jawaban tidak valid"})
	}
	if req.DurationSec < 0 || req.DurationSec > 4*3600 {
		req.DurationSec = 0
	}

	ctx := c.Request().Context()
	var examID, skill string
	var rawQuestions []byte
	err := sharedExamPool.QueryRow(ctx, `
        SELECT exam_id, skill, questions FROM exam_questions
        WHERE id = $1 AND skill IN ('reading', 'listening')
    `, req.PackageID).Scan(&examID, &skill, &rawQuestions)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "paket soal tidak ditemukan"})
	}
	var questions []ExamMCQItem
	if err := json.Unmarshal(rawQuestions, &questions); err != nil || len(questions) == 0 || len(req.Answers) != len(questions) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "jumlah jawaban tidak sesuai jumlah soal"})
	}

	correct := 0
	for i, q := range questions {
		if req.Answers[i] == q.CorrectIndex {
			correct++
		}
	}
	score := estimateExamScore(examID, correct, len(questions))
	answers, _ := json.Marshal(req.Answers)
	if _, err := sharedExamPool.Exec(ctx, `
        INSERT INTO attempts (user_id, exam_id, section, answer, is_correct, score, duration_sec)
        VALUES ($1, $2, $3, $4, $5, $6, $7)
    `, userID, examID, skill, string(answers), correct == len(questions), score, req.DurationSec); err != nil {
		log.Printf("[exam_bank] gagal menyimpan attempt: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan skor"})
	}
	return c.JSON(http.StatusOK, map[string]any{"correct": correct, "total": len(questions), "score": score})
}

func buildExamPageData(c echo.Context, title string) map[string]interface{} {
	data := map[string]interface{}{
		"Title":       title,
		"ActivePage":  "exam",
		"CurrentPath": "/exam",
	}
	userID, ok := c.Get("user_id").(int64)
	if ok && userID > 0 && sharedExamPool != nil {
		if user, err := repository.FindUserByID(c.Request().Context(), sharedExamPool, userID); err == nil && user != nil {
			userRepo := repository.NewUserRepository(sharedExamPool)
			dash := userRepo.GetUserDashboardData(c.Request().Context(), user.ID)
			weekJSON, _ := json.Marshal(dash.WeekDays)
			data["User"] = user
			data["UserInitial"] = userInitial(user.Email)
			data["Dash"] = dash
			data["WeekDaysJSON"] = string(weekJSON)
			data["HeaderStreak"] = dash.Streak
		}
	}
	return data
}

func renderExamTemplate(primaryTpl, secondaryTpl, title string) echo.HandlerFunc {
	return func(c echo.Context) error {
		data := buildExamPageData(c, title)
		if err := c.Render(http.StatusOK, primaryTpl, data); err == nil {
			return nil
		}
		if secondaryTpl != "" {
			if err := c.Render(http.StatusOK, secondaryTpl, data); err == nil {
				return nil
			}
		}

		layoutPath := filepath.Join("web", "templates", "layout.html")
		for _, tplName := range []string{primaryTpl, secondaryTpl} {
			if tplName == "" {
				continue
			}
			pagePath := filepath.Join("web", "templates", tplName)
			if _, err := os.Stat(pagePath); err == nil {
				tmpl, parseErr := template.New(filepath.Base(layoutPath)).Funcs(TemplateFuncMap()).ParseFiles(layoutPath, pagePath)
				if parseErr == nil {
					c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
					c.Response().WriteHeader(http.StatusOK)
					return tmpl.ExecuteTemplate(c.Response().Writer, "layout", data)
				}
			}
		}
		return c.String(http.StatusInternalServerError, "Unable to render "+primaryTpl)
	}
}

func RegisterExamQuestionBank(g *echo.Group, pool *pgxpool.Pool) {
	if g == nil {
		return
	}
	SetExamDBPool(pool)

	g.GET("/api/exam/questions", GetExamQuestions)
	g.POST("/api/exam/attempts", SubmitExamAttempt)
	g.GET("/api/exam/listening/questions", GetListeningQuestions)

	g.GET("/exam/reading", renderExamTemplate("exam_reading.html", "reading.html", "Reading Practice — EngCoach"))
	g.GET("/exam/listening", renderExamTemplate("exam_listening.html", "listening.html", "Listening Practice — EngCoach"))
	g.GET("/exam/mock", renderExamTemplate("exam_mock.html", "mock.html", "Mini Mock Test — EngCoach"))
}

func fallbackExamPackages(skill string) []ExamQuestionPackage {
	all := []ExamQuestionPackage{
		{
			ID:          1,
			ExamID:      "ielts_reading_01",
			Skill:       "reading",
			Title:       "Urban Vertical Farming & Closed-Loop Hydroponics",
			PassageText: "Urban vertical farming has transitioned from experimental rooftop greenhouses to automated multi-story facilities capable of producing leafy greens year-round inside dense metropolitan areas.\n\nBy recirculating nutrient-rich water in closed-loop hydroponic and aeroponic systems, modern vertical farms reduce freshwater consumption by up to 90 percent compared to conventional open-field agriculture.\n\nNevertheless, high electricity demand for artificial lighting and HVAC climate regulation remains the primary economic barrier preventing vertical farms from scaling staple grain production.",
			Questions: []ExamMCQItem{
				{
					ID:           1,
					Question:     "1. What is the main environmental advantage of closed-loop hydroponic systems?",
					Options:      []string{"A. They eliminate artificial lighting", "B. They reduce freshwater consumption by up to 90 percent", "C. They grow staple grains outdoors", "D. They remove climate control needs"},
					CorrectIndex: 1,
					Explanation:  "Paragraf kedua menyatakan sistem hidroponik tertutup mengurangi konsumsi air tawar hingga 90 persen.",
				},
				{
					ID:           2,
					Question:     "2. Why have vertical farms struggled to scale staple grain production?",
					Options:      []string{"A. High electricity costs for lighting and climate control", "B. Shortage of urban buildings", "C. Pesticide contamination", "D. Single annual harvest"},
					CorrectIndex: 0,
					Explanation:  "Paragraf ketiga menjelaskan tingginya kebutuhan listrik menjadi hambatan ekonomi utama.",
				},
			},
		},
		{
			ID:          2,
			ExamID:      "ielts_listening_01",
			Skill:       "listening",
			Title:       "Section 1: Central University Library Orientation",
			PassageText: "Good morning everyone, and welcome to the Central University Library orientation. Undergraduate students may borrow up to ten books for three weeks, whereas postgraduate researchers are permitted to borrow twenty items for six weeks. Please remember that the quiet study zone on the third floor requires all mobile phones to be switched to silent mode, and group discussions should take place in the collaborative pods on the ground floor.",
			Questions: []ExamMCQItem{
				{
					ID:           1,
					Question:     "1. How many books can undergraduate students borrow at one time?",
					Options:      []string{"A. Up to 10 books for 3 weeks", "B. Up to 20 books for 6 weeks", "C. Up to 6 books for 10 weeks", "D. Unlimited books"},
					CorrectIndex: 0,
					Explanation:  "Mahasiswa S1 (undergraduate) dapat meminjam hingga 10 buku selama 3 minggu.",
				},
				{
					ID:           2,
					Question:     "2. Where is the quiet study zone located?",
					Options:      []string{"A. Ground floor", "B. Second floor", "C. Third floor", "D. Basement"},
					CorrectIndex: 2,
					Explanation:  "Zona belajar tenang berada di lantai tiga (third floor).",
				},
			},
		},
	}

	if skill == "" || skill == "all" {
		return all
	}
	var filtered []ExamQuestionPackage
	for _, p := range all {
		if p.Skill == skill {
			filtered = append(filtered, p)
		}
	}
	return filtered
}

var taskPrefix = regexp.MustCompile(`(?i)^((IELTS|TOEFL|Writing)\s+)?TASK\s*\d\s*:\s*(Writing Task \d\s*:\s*)?`)

// TemplateFuncMap provides custom template helpers such as "json" for html/template.
func TemplateFuncMap() template.FuncMap {
	return template.FuncMap{
		"json": func(v interface{}) (template.JS, error) {
			b, err := json.Marshal(v)
			if err != nil {
				return template.JS("null"), err
			}
			return template.JS(b), nil
		},
		"safeHTML": func(s string) template.HTML {
			return template.HTML(s)
		},
		// Judul di bank soal mengulang label yang sudah tampil sebagai tag.
		"taskTitle": func(s string) string { return taskPrefix.ReplaceAllString(s, "") },
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"mul": func(a, b int) int { return a * b },
		"div": func(a, b int) int {
			if b == 0 {
				return 0
			}
			return a / b
		},
		"seq": func(n int) []int {
			if n <= 0 {
				return nil
			}
			out := make([]int, n)
			for i := 0; i < n; i++ {
				out[i] = i
			}
			return out
		},
		"lower":    strings.ToLower,
		"upper":    strings.ToUpper,
		"contains": strings.Contains,
		"default": func(def, val interface{}) interface{} {
			if val == nil || val == "" || val == 0 {
				return def
			}
			return val
		},
	}
}
