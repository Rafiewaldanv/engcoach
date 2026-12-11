package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/labstack/echo/v4"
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
	AudioURL    *string       `json:"audio_url"`
	Questions   []ExamMCQItem `json:"questions"`
}

var (
	examBankOnce sync.Once
	examBankDB   *sql.DB
)

func resolveDatabaseURL() string {
	if u := strings.TrimSpace(os.Getenv("DATABASE_URL")); u != "" {
		return u
	}
	for _, envFile := range []string{".env", "../.env"} {
		raw, err := os.ReadFile(envFile)
		if err != nil {
			continue
		}
		for _, rawLine := range strings.Split(string(raw), "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "DATABASE_URL=") {
				val := strings.TrimPrefix(line, "DATABASE_URL=")
				val = strings.Trim(val, `"'`)
				return strings.TrimSpace(val)
			}
		}
	}
	return ""
}

func getExamBankDB() *sql.DB {
	examBankOnce.Do(func() {
		dbURL := resolveDatabaseURL()
		if dbURL == "" {
			return
		}
		db, err := sql.Open("pgx", dbURL)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := db.PingContext(ctx); err != nil {
			_ = db.Close()
			return
		}
		examBankDB = db
		ensureExamQuestionsSeeded(ctx, db)
	})
	return examBankDB
}

func ensureExamQuestionsSeeded(ctx context.Context, db *sql.DB) {
	if db == nil {
		return
	}
	for _, migDir := range []string{"migrations", filepath.Join("..", "migrations")} {
		entries, err := os.ReadDir(migDir)
		if err != nil {
			continue
		}
		var upFiles []string
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".up.sql") {
				upFiles = append(upFiles, filepath.Join(migDir, entry.Name()))
			}
		}
		sort.Strings(upFiles)
		for _, f := range upFiles {
			sqlBytes, readErr := os.ReadFile(f)
			if readErr == nil && len(sqlBytes) > 0 {
				_, _ = db.ExecContext(ctx, string(sqlBytes))
			}
		}
		return
	}
}

func queryExamPackagesFromDB(ctx context.Context, skill string) ([]ExamQuestionPackage, string) {
	db := getExamBankDB()
	if db == nil {
		return nil, "fallback"
	}

	var rows *sql.Rows
	var err error
	if skill == "" || skill == "all" {
		rows, err = db.QueryContext(ctx, `
            SELECT id, exam_id, skill, title, passage_text, audio_url, questions
            FROM exam_questions
            ORDER BY id ASC
        `)
	} else {
		rows, err = db.QueryContext(ctx, `
            SELECT id, exam_id, skill, title, passage_text, audio_url, questions
            FROM exam_questions
            WHERE LOWER(skill) = $1
            ORDER BY id ASC
        `, strings.ToLower(skill))
	}
	if err != nil {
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

	packages, source := queryExamPackagesFromDB(ctx, skill)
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

func renderExamTemplate(primaryTpl, secondaryTpl, title string) echo.HandlerFunc {
	return func(c echo.Context) error {
		data := map[string]interface{}{
			"Title":      title,
			"ActivePage": "exam",
		}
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

func RegisterExamQuestionBank(e *echo.Echo) {
	if e == nil {
		return
	}

	e.GET("/api/exam/questions", GetExamQuestions)
	e.GET("/api/exam/listening/questions", GetListeningQuestions)

	e.GET("/exam/reading", renderExamTemplate("exam_reading.html", "reading.html", "IELTS Reading Practice"))
	e.GET("/exam/listening", renderExamTemplate("exam_listening.html", "listening.html", "IELTS Listening Practice"))
	e.GET("/exam/placement", renderExamTemplate("exam_placement.html", "placement.html", "Diagnostic Placement Test"))
	e.GET("/exam/mock", renderExamTemplate("exam_mock.html", "mock.html", "IELTS Mini Mock Test"))

	hasPlacementStart := false
	for _, r := range e.Routes() {
		if r.Method == http.MethodPost && r.Path == "/api/exam/placement/start" {
			hasPlacementStart = true
			break
		}
	}
	if !hasPlacementStart {
		e.POST("/api/exam/placement/start", StartPlacementDiagnostic)
	}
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
