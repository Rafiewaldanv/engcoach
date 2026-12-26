package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	githubRepoOwner = "LuchoBazz"
	githubRepoName  = "ielts-ai-dataset"
	githubBranch    = "main"
	targetExamID    = "ielts_academic"
	targetSection   = "writing"
)

type WritingTaskDetail struct {
	ID              int      `json:"id"`
	TaskNumber      string   `json:"task_number"`
	TaskType        string   `json:"task_type"`
	Topic           string   `json:"topic"`
	Instruction     string   `json:"instruction"`
	Prompt          string   `json:"prompt"`
	VisualData      string   `json:"visual_data,omitempty"`
	MinWords        int      `json:"min_words"`
	DurationMinutes int      `json:"duration_minutes"`
	ScoringCriteria []string `json:"scoring_criteria"`
	SampleAnswer    string   `json:"sample_answer,omitempty"`
	SourceURL       string   `json:"source_url"`
}

type WritingSeedRow struct {
	ExamID          string
	Section         string
	TaskType        string
	Topic           string
	Title           string
	Instruction     string
	Prompt          string
	PassageText     string
	VisualData      string
	Sample          string
	MinWords        int
	DurationMinutes int
	Criteria        []string
	SourceURL       string
	Details         []WritingTaskDetail
}

type githubTreeResponse struct {
	Tree []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"tree"`
}

type hfRowsResponse struct {
	Rows []struct {
		RowIdx int                    `json:"row_idx"`
		Row    map[string]interface{} `json:"row"`
	} `json:"rows"`
}

func loadDotEnv() {
	for _, envPath := range []string{".env", "../.env"} {
		raw, err := os.ReadFile(envPath)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			parts := strings.SplitN(trimmed, "=", 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			if key != "" && os.Getenv(key) == "" {
				_ = os.Setenv(key, val)
			}
		}
	}
}

func httpGetBytes(client *http.Client, targetURL string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "EngCoach-IELTS-Writing-Seeder/4.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func defaultWritingCriteria() []string {
	return []string{
		"Task Achievement / Task Response (25%)",
		"Coherence and Cohesion (25%)",
		"Lexical Resource (25%)",
		"Grammatical Range and Accuracy (25%)",
	}
}

func asString(v interface{}) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int(t)) {
			return strconv.Itoa(int(t))
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case []interface{}:
		var parts []string
		for _, elem := range t {
			if s := asString(elem); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]interface{}:
		for _, k := range []string{"src", "url", "text", "prompt", "content", "description", "summary", "essay", "body", "value"} {
			if sub, ok := t[k]; ok {
				if s := asString(sub); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func firstNonEmpty(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if val, ok := m[k]; ok {
			if s := asString(val); s != "" {
				return s
			}
		}
	}
	return ""
}

func toMap(v interface{}) map[string]interface{} {
	if m, ok := v.(map[string]interface{}); ok {
		return m
	}
	return nil
}

func toSlice(v interface{}) []interface{} {
	if arr, ok := v.([]interface{}); ok {
		return arr
	}
	return nil
}

func shortenTitle(prompt string, fallback string) string {
	clean := strings.Join(strings.Fields(prompt), " ")
	if clean == "" {
		return fallback
	}
	for _, sep := range []string{". ", "? ", "! "} {
		if idx := strings.Index(clean, sep); idx > 20 && idx <= 85 {
			return clean[:idx+1]
		}
	}
	if len(clean) > 78 {
		return clean[:75] + "..."
	}
	return clean
}

func normalizePromptKey(prompt string) string {
	low := strings.ToLower(strings.Join(strings.Fields(prompt), " "))
	if len(low) > 140 {
		low = low[:140]
	}
	return low
}

func discoverGitHubWritingURLs(client *http.Client) []string {
	var urls []string
	seen := make(map[string]bool)
	addURL := func(u string) {
		if u != "" && !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}

	treeAPI := fmt.Sprintf("https://api.github.com/repos/%s/%s/git/trees/%s?recursive=1", githubRepoOwner, githubRepoName, githubBranch)
	if body, status, err := httpGetBytes(client, treeAPI); err == nil && status == http.StatusOK {
		var tree githubTreeResponse
		if json.Unmarshal(body, &tree) == nil {
			for _, item := range tree.Tree {
				if item.Type == "blob" && strings.HasSuffix(strings.ToLower(item.Path), ".json") {
					lp := strings.ToLower(item.Path)
					if strings.Contains(lp, "/writing/") && !strings.Contains(lp, "general-training") {
						addURL(fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", githubRepoOwner, githubRepoName, githubBranch, item.Path))
					}
				}
			}
		}
	}

	for _, p := range []string{
		"datasets/synthetic-official-mocks/writing/ielts-writing-academic-001.json",
		"datasets/practice-drills/writing/ielts-writing-academic-band-8.0-test-001.json",
	} {
		addURL(fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", githubRepoOwner, githubRepoName, githubBranch, p))
	}
	return urls
}

func parseGitHubWritingJSON(rawURL string, rawBytes []byte) []WritingSeedRow {
	var parsed interface{}
	if err := json.Unmarshal(rawBytes, &parsed); err != nil {
		return nil
	}
	root := toMap(parsed)
	if root == nil {
		return nil
	}

	baseTitle := firstNonEmpty(root, "title", "test_title", "name", "exam_title")
	if baseTitle == "" {
		baseTitle = strings.ReplaceAll(strings.TrimSuffix(path.Base(rawURL), ".json"), "-", " ")
	}

	type taskEntry struct {
		label string
		data  map[string]interface{}
	}
	var tasks []taskEntry
	for _, listKey := range []string{"tasks", "writing_tasks", "parts", "sections", "prompts", "questions"} {
		if arr := toSlice(root[listKey]); len(arr) > 0 {
			for idx, item := range arr {
				if tm := toMap(item); tm != nil {
					tasks = append(tasks, taskEntry{label: fmt.Sprintf("Task %d", idx+1), data: tm})
				}
			}
			break
		}
	}
	if len(tasks) == 0 {
		tasks = append(tasks, taskEntry{label: "Task 2", data: root})
	}

	var rows []WritingSeedRow
	for idx, entry := range tasks {
		tm := entry.data
		taskLabel := firstNonEmpty(tm, "task", "task_number", "part", "task_type")
		if taskLabel == "" {
			taskLabel = entry.label
		}
		isTask1 := strings.Contains(strings.ToLower(taskLabel), "1")
		taskCode := "task_2"
		minWords := 250
		duration := 40
		if isTask1 {
			taskCode = "task_1"
			minWords = 150
			duration = 20
		}

		topic := firstNonEmpty(tm, "topic", "theme", "title", "heading")
		if topic == "" {
			topic = baseTitle
		}
		fullTitle := fmt.Sprintf("IELTS %s: %s", strings.ToUpper(strings.ReplaceAll(taskCode, "_", " ")), topic)

		instruction := firstNonEmpty(tm, "instruction", "instructions", "directions")
		prompt := firstNonEmpty(tm, "prompt", "question", "question_text", "task_prompt", "statement", "essay_prompt", "description", "text")
		if prompt == "" {
			continue
		}
		visualData := firstNonEmpty(tm, "visual_description", "chart_description", "graph_description", "chart_data", "table_data", "diagram")

		var sb strings.Builder
		if instruction != "" && !strings.Contains(prompt, instruction) {
			sb.WriteString(instruction + "\n\n")
		}
		sb.WriteString(prompt)
		if visualData != "" {
			sb.WriteString("\n\n[Visual / Chart Data]\n" + visualData)
		}
		fullPassage := strings.TrimSpace(sb.String())
		sampleAnswer := firstNonEmpty(tm, "sample_answer", "model_answer", "example_essay", "band_9_sample", "sample_essay", "answer")

		detail := WritingTaskDetail{
			ID:              idx + 1,
			TaskNumber:      taskLabel,
			TaskType:        taskCode,
			Topic:           topic,
			Instruction:     instruction,
			Prompt:          prompt,
			VisualData:      visualData,
			MinWords:        minWords,
			DurationMinutes: duration,
			ScoringCriteria: defaultWritingCriteria(),
			SampleAnswer:    sampleAnswer,
			SourceURL:       rawURL,
		}

		rows = append(rows, WritingSeedRow{
			ExamID:          targetExamID,
			Section:         targetSection,
			TaskType:        taskCode,
			Topic:           topic,
			Title:           fullTitle,
			Instruction:     instruction,
			Prompt:          fullPassage,
			PassageText:     fullPassage,
			VisualData:      visualData,
			Sample:          sampleAnswer,
			MinWords:        minWords,
			DurationMinutes: duration,
			Criteria:        defaultWritingCriteria(),
			SourceURL:       rawURL,
			Details:         []WritingTaskDetail{detail},
		})
	}
	return rows
}

func fetchHuggingFaceTask1(client *http.Client, targetCount int) []WritingSeedRow {
	apiURL := "https://datasets-server.huggingface.co/rows?dataset=hai2131%2FIELTS-essays-task-1&config=default&split=train&offset=0&length=100"
	body, status, err := httpGetBytes(client, apiURL)
	if err != nil || status != http.StatusOK {
		return nil
	}

	var parsed hfRowsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}

	var out []WritingSeedRow
	seen := make(map[string]bool)

	for _, item := range parsed.Rows {
		if len(out) >= targetCount {
			break
		}
		r := item.Row
		promptText := firstNonEmpty(r, "Question", "question", "Prompt", "prompt", "Task", "task", "Topic", "topic")
		sampleEssay := firstNonEmpty(r, "Essay", "essay", "Answer", "answer", "Sample", "sample")
		chartType := firstNonEmpty(r, "Type", "type", "Category", "category", "Chart_Type", "chart_type")
		imageURL := firstNonEmpty(r, "Image", "image", "image_url", "url")

		lowPrompt := strings.ToLower(promptText)
		if len(promptText) < 30 || strings.Contains(lowPrompt, "the candidate") || strings.Contains(lowPrompt, "task achievement:") || strings.Contains(lowPrompt, "band score") {
			continue
		}

		key := normalizePromptKey(promptText)
		if seen[key] {
			continue
		}
		seen[key] = true

		if chartType == "" {
			switch {
			case strings.Contains(lowPrompt, "bar chart"):
				chartType = "Bar Chart"
			case strings.Contains(lowPrompt, "line graph"):
				chartType = "Line Graph"
			case strings.Contains(lowPrompt, "pie chart"):
				chartType = "Pie Chart"
			case strings.Contains(lowPrompt, "table"):
				chartType = "Table"
			case strings.Contains(lowPrompt, "map"):
				chartType = "Map Comparison"
			case strings.Contains(lowPrompt, "process") || strings.Contains(lowPrompt, "diagram"):
				chartType = "Process Diagram"
			default:
				chartType = "Academic Visual Data"
			}
		}

		instruction := "Summarise the information by selecting and reporting the main features, and make comparisons where relevant. Write at least 150 words."
		fullPassage := promptText
		if !strings.Contains(lowPrompt, "150 words") {
			fullPassage = promptText + "\n\n" + instruction
		}

		title := fmt.Sprintf("IELTS TASK 1 (%s): %s", chartType, shortenTitle(promptText, chartType))
		sourceRef := "https://huggingface.co/datasets/hai2131/IELTS-essays-task-1"

		detail := WritingTaskDetail{
			ID:              len(out) + 1,
			TaskNumber:      "Task 1",
			TaskType:        "task_1",
			Topic:           chartType,
			Instruction:     instruction,
			Prompt:          promptText,
			VisualData:      imageURL,
			MinWords:        150,
			DurationMinutes: 20,
			ScoringCriteria: defaultWritingCriteria(),
			SampleAnswer:    sampleEssay,
			SourceURL:       sourceRef,
		}

		out = append(out, WritingSeedRow{
			ExamID:          targetExamID,
			Section:         targetSection,
			TaskType:        "task_1",
			Topic:           chartType,
			Title:           title,
			Instruction:     instruction,
			Prompt:          fullPassage,
			PassageText:     fullPassage,
			VisualData:      imageURL,
			Sample:          sampleEssay,
			MinWords:        150,
			DurationMinutes: 20,
			Criteria:        defaultWritingCriteria(),
			SourceURL:       sourceRef,
			Details:         []WritingTaskDetail{detail},
		})
	}
	return out
}

func fetchHuggingFaceTask2(client *http.Client, targetCount int) []WritingSeedRow {
	apiURL := "https://datasets-server.huggingface.co/rows?dataset=chillies%2FIELTS-writing-task-2-evaluation&config=default&split=train&offset=0&length=100"
	body, status, err := httpGetBytes(client, apiURL)
	if err != nil || status != http.StatusOK {
		return nil
	}

	var parsed hfRowsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}

	var out []WritingSeedRow
	seen := make(map[string]bool)

	for _, item := range parsed.Rows {
		if len(out) >= targetCount {
			break
		}
		r := item.Row
		promptText := firstNonEmpty(r, "prompt", "question", "topic", "task")
		sampleEssay := firstNonEmpty(r, "essay", "answer", "response", "text")

		if len(promptText) < 35 {
			continue
		}
		key := normalizePromptKey(promptText)
		if seen[key] {
			continue
		}
		seen[key] = true

		instruction := "Give reasons for your answer and include any relevant examples from your own knowledge or experience. Write at least 250 words."
		fullPassage := promptText
		if !strings.Contains(strings.ToLower(promptText), "250 words") {
			fullPassage = promptText + "\n\n" + instruction
		}

		topic := shortenTitle(promptText, "Academic Argumentative Essay")
		title := fmt.Sprintf("IELTS TASK 2: %s", topic)
		sourceRef := "https://huggingface.co/datasets/chillies/IELTS-writing-task-2-evaluation"

		detail := WritingTaskDetail{
			ID:              len(out) + 1,
			TaskNumber:      "Task 2",
			TaskType:        "task_2",
			Topic:           topic,
			Instruction:     instruction,
			Prompt:          promptText,
			MinWords:        250,
			DurationMinutes: 40,
			ScoringCriteria: defaultWritingCriteria(),
			SampleAnswer:    sampleEssay,
			SourceURL:       sourceRef,
		}

		out = append(out, WritingSeedRow{
			ExamID:          targetExamID,
			Section:         targetSection,
			TaskType:        "task_2",
			Topic:           topic,
			Title:           title,
			Instruction:     instruction,
			Prompt:          fullPassage,
			PassageText:     fullPassage,
			Sample:          sampleEssay,
			MinWords:        250,
			DurationMinutes: 40,
			Criteria:        defaultWritingCriteria(),
			SourceURL:       sourceRef,
			Details:         []WritingTaskDetail{detail},
		})
	}
	return out
}

func main() {
	loadDotEnv()

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dbURL == "" {
		log.Fatal("DATABASE_URL tidak ditemukan di environment maupun file .env")
	}

	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		log.Fatalf("Gagal membuka koneksi PostgreSQL: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("Gagal terhubung ke PostgreSQL: %v", err)
	}
	fmt.Println("1. Terhubung ke PostgreSQL.")

	dropConstraintSQL := `
    DO $$
    DECLARE r RECORD;
    BEGIN
        FOR r IN
            SELECT conname
            FROM pg_constraint
            WHERE conrelid = 'public.questions'::regclass
              AND contype = 'c'
              AND pg_get_constraintdef(oid) ILIKE '%task_type%'
        LOOP
            EXECUTE format('ALTER TABLE public.questions DROP CONSTRAINT IF EXISTS %I', r.conname);
        END LOOP;
    END $$;
    ALTER TABLE public.questions ADD CONSTRAINT questions_task_type_check CHECK (task_type IN ('task_1', 'task_2', 'essay', 'mcq', 'tfng', 'matching', 'fill_blank', 'speaking_part1', 'speaking_part2', 'speaking_part3', 'part1', 'part2', 'part3', 'academic_discussion'));
    `
	_, _ = db.ExecContext(ctx, dropConstraintSQL)

	client := &http.Client{Timeout: 25 * time.Second}
	var allWritingRows []WritingSeedRow
	seenPrompts := make(map[string]bool)

	appendUnique := func(items []WritingSeedRow) int {
		added := 0
		for _, item := range items {
			k := normalizePromptKey(item.Prompt)
			if k == "" || seenPrompts[k] {
				continue
			}
			seenPrompts[k] = true
			allWritingRows = append(allWritingRows, item)
			added++
		}
		return added
	}

	fmt.Println("2. Mengambil dataset IELTS Writing Task 1 & Task 2...")
	for _, u := range discoverGitHubWritingURLs(client) {
		if body, status, err := httpGetBytes(client, u); err == nil && status == http.StatusOK {
			n := appendUnique(parseGitHubWritingJSON(u, body))
			if n > 0 {
				fmt.Printf("   [GitHub LuchoBazz] +%d task dari %s\n", n, path.Base(u))
			}
		}
	}

	hfT1 := fetchHuggingFaceTask1(client, 14)
	fmt.Printf("   [HuggingFace Task 1] +%d soal Academic Task 1 (150 kata, 20 menit)\n", appendUnique(hfT1))

	hfT2 := fetchHuggingFaceTask2(client, 18)
	fmt.Printf("   [HuggingFace Task 2] +%d soal Academic Task 2 (250 kata, 40 menit)\n", appendUnique(hfT2))

	if len(allWritingRows) == 0 {
		log.Fatal("Gagal mengunduh dataset Writing (0 soal diperoleh). Database dibiarkan utuh tanpa perubahan.")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		log.Fatalf("Gagal memulai transaksi database: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	insertedQuestions := 0
	for _, r := range allWritingRows {
		detailsJSON, _ := json.Marshal(r.Details)

		var existingExamQID int64
		errExamQ := tx.QueryRowContext(ctx, `
            SELECT id FROM exam_questions
            WHERE exam_id = $1 AND skill = $2 AND title = $3
            LIMIT 1
        `, targetExamID, targetSection, r.Title).Scan(&existingExamQID)
		if errExamQ == nil && existingExamQID > 0 {
			if _, err := tx.ExecContext(ctx, `
                UPDATE exam_questions
                SET passage_text = $1, questions = $2::jsonb
                WHERE id = $3
            `, r.PassageText, string(detailsJSON), existingExamQID); err != nil {
				log.Fatalf("Gagal update exam_questions: %v", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
                INSERT INTO exam_questions (exam_id, skill, title, passage_text, audio_url, questions)
                VALUES ($1, $2, $3, $4, NULL, $5::jsonb)
            `, targetExamID, targetSection, r.Title, r.PassageText, string(detailsJSON)); err != nil {
				log.Fatalf("Gagal insert exam_questions: %v", err)
			}
		}

		timeLimitSec := r.DurationMinutes * 60
		taskLabel := "Task 2 · Essay"
		if r.TaskType == "task_1" {
			taskLabel = "Task 1 · Report"
		}

		payloadMap := map[string]interface{}{
			"title":            r.Title,
			"topic":            r.Topic,
			"task_type":        r.TaskType,
			"task_label":       taskLabel,
			"instruction":      r.Instruction,
			"prompt":           r.Prompt,
			"question":         r.Prompt,
			"visual_data":      r.VisualData,
			"image_url":        r.VisualData,
			"min_words":        r.MinWords,
			"word_limit":       r.MinWords,
			"duration_minutes": r.DurationMinutes,
			"time_limit":       r.DurationMinutes,
			"time_limit_sec":   timeLimitSec,
			"criteria":         r.Criteria,
			"scoring_criteria": r.Criteria,
			"sample_answer":    r.Sample,
			"model_answer":     r.Sample,
			"source_url":       r.SourceURL,
		}
		payloadBytes, err := json.Marshal(payloadMap)
		if err != nil {
			continue
		}

		pgArrayLiteral := fmt.Sprintf(`{"ielts","%s","writing","%s"}`, targetExamID, r.TaskType)

		var existingQID int64
		errQ := tx.QueryRowContext(ctx, `
            SELECT id FROM questions
            WHERE exam_id = $1 AND LOWER(section) = LOWER($2) AND payload->>'title' = $3
            LIMIT 1
        `, targetExamID, targetSection, r.Title).Scan(&existingQID)
		if errQ == nil && existingQID > 0 {
			if _, err := tx.ExecContext(ctx, `
                UPDATE questions
                SET task_type = $1, difficulty = $2, payload = $3::jsonb, tags = $4::text[]
                WHERE id = $5
            `, r.TaskType, "medium", string(payloadBytes), pgArrayLiteral, existingQID); err != nil {
				log.Fatalf("Gagal update questions: %v", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
                INSERT INTO questions (exam_id, section, task_type, difficulty, payload, tags)
                VALUES ($1, $2, $3, $4, $5::jsonb, $6::text[])
            `, targetExamID, targetSection, r.TaskType, "medium", string(payloadBytes), pgArrayLiteral); err != nil {
				log.Fatalf("Gagal insert questions: %v", err)
			}
		}
		insertedQuestions++
	}

	if err := tx.Commit(); err != nil {
		log.Fatalf("Gagal commit transaksi seeder: %v", err)
	}

	var countT1, countT2 int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM questions WHERE LOWER(section) = 'writing' AND task_type = 'task_1'`).Scan(&countT1)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM questions WHERE LOWER(section) = 'writing' AND task_type = 'task_2'`).Scan(&countT2)
	fmt.Printf("3. SELESAI! Total %d soal Writing di-upsert aman tanpa menghapus riwayat user (Task 1 = %d soal, Task 2 = %d soal).\n", insertedQuestions, countT1, countT2)
}
