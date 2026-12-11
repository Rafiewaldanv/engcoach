package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/service"
)

type PlacementHandler struct {
	placementSvc *service.PlacementService
	planSvc      *service.StudyPlanService
}

func NewPlacementHandler(placementSvc *service.PlacementService, planSvc *service.StudyPlanService) *PlacementHandler {
	return &PlacementHandler{
		placementSvc: placementSvc,
		planSvc:      planSvc,
	}
}

func sanitizePlacementQuestion(q service.PlacementQuestion) service.PlacementQuestion {
	q.Explanation = ""
	return q
}

// GET /exam/placement — halaman mulai & pengerjaan adaptif
func (h *PlacementHandler) ShowPlacementPage(c echo.Context) error {
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	examID := strings.TrimSpace(c.QueryParam("exam"))
	if examID == "" {
		examID = "ielts_academic"
	}

	return c.Render(http.StatusOK, "exam_placement.html", map[string]any{
		"Title":       "Adaptive Placement Test — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"DefaultExam": examID,
	})
}

type startPlacementRequest struct {
	ExamID string `json:"exam_id"`
}

// POST /api/exam/placement/start — return session_id + soal pertama (tanpa explanation)
func (h *PlacementHandler) StartPlacement(c echo.Context) error {
	userID, _ := c.Get("user_id").(int64)

	var req startPlacementRequest
	_ = c.Bind(&req)
	if req.ExamID == "" {
		req.ExamID = "ielts_academic"
	}

	sess, err := h.placementSvc.StartPlacement(c.Request().Context(), userID, req.ExamID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal memulai placement test"})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"session_id":      sess.ID,
		"exam_id":         sess.ExamID,
		"total_questions": sess.TotalQuestions,
		"current_index":   0,
		"question":        sanitizePlacementQuestion(sess.Questions[0]),
	})
}

type answerPlacementRequest struct {
	SessionID string `json:"session_id"`
	Index     int    `json:"index"`
	Answer    int    `json:"answer"`
}

// POST /api/exam/placement/answer — validasi kepemilikan & urutan, return next question atau result
func (h *PlacementHandler) AnswerPlacement(c echo.Context) error {
	userID, _ := c.Get("user_id").(int64)

	var req answerPlacementRequest
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.SessionID) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "request tidak valid"})
	}

	ctx := c.Request().Context()
	sess, isCorrect, explanation, err := h.placementSvc.SubmitAnswer(ctx, userID, req.SessionID, req.Index, req.Answer)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	if sess.CurrentIndex >= sess.TotalQuestions {
		res, err := h.placementSvc.FinishPlacement(ctx, userID, sess.ID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyelesaikan placement test"})
		}
		return c.JSON(http.StatusOK, map[string]any{
			"done":        true,
			"is_correct":  isCorrect,
			"explanation": explanation,
			"result_id":   res.ID,
			"result":      res,
		})
	}

	nextQ := sanitizePlacementQuestion(sess.Questions[sess.CurrentIndex])
	return c.JSON(http.StatusOK, map[string]any{
		"done":            false,
		"is_correct":      isCorrect,
		"explanation":     explanation,
		"current_index":   sess.CurrentIndex,
		"total_questions": sess.TotalQuestions,
		"difficulty":      nextQ.Difficulty,
		"question":        nextQ,
	})
}

// GET /exam/placement/result/:id — render result khusus pemilik user_id
func (h *PlacementHandler) ShowPlacementResult(c echo.Context) error {
	userID, _ := c.Get("user_id").(int64)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return c.Redirect(http.StatusSeeOther, "/exam/placement")
	}

	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	res, err := h.placementSvc.GetPlacementResult(c.Request().Context(), userID, id)
	if err != nil {
		return c.Redirect(http.StatusSeeOther, "/exam/placement")
	}

	return c.Render(http.StatusOK, "exam_placement_result.html", map[string]any{
		"Title":       "Diagnostic Result — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"Result":      res,
	})
}

type regeneratePlanRequest struct {
	ExamID      string             `json:"exam_id"`
	TargetBand  float64            `json:"target_band"`
	Weeks       int                `json:"weeks"`
	WeaknessMap map[string]float64 `json:"weakness_map"`
}

// POST /api/exam/plan/generate — trigger generate study plan dari halaman result
func (h *PlacementHandler) GenerateStudyPlanAPI(c echo.Context) error {
	userID, _ := c.Get("user_id").(int64)
	var req regeneratePlanRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "request tidak valid"})
	}

	plan, err := h.planSvc.GeneratePlan(
		c.Request().Context(),
		userID,
		req.ExamID,
		req.TargetBand,
		req.Weeks,
		req.WeaknessMap,
	)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal membuat study plan"})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"plan_id":      plan.ID,
		"redirect_url": "/exam/plan",
	})
}

// GET /exam/plan — render study plan
func (h *PlacementHandler) ShowStudyPlanPage(c echo.Context) error {
	userID, _ := c.Get("user_id").(int64)
	email, _ := c.Get("email").(string)
	initial := "U"
	if len(email) > 0 {
		initial = strings.ToUpper(email[:1])
	}

	plan, err := h.planSvc.GetLatestPlan(c.Request().Context(), userID)
	if err != nil {
		return c.Redirect(http.StatusSeeOther, "/exam/placement")
	}

	return c.Render(http.StatusOK, "exam_plan.html", map[string]any{
		"Title":       plan.Title + " — EngCoach",
		"UserInitial": initial,
		"CurrentPath": "/exam",
		"Plan":        plan,
	})
}

type togglePlanTaskRequest struct {
	Week int `json:"week"`
	Day  int `json:"day"`
}

// PATCH /api/exam/plan/:id/toggle — simpan status centang harian study plan ke PostgreSQL
func (h *PlacementHandler) ToggleStudyPlanTaskAPI(c echo.Context) error {
	userID, _ := c.Get("user_id").(int64)
	planID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || planID <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "plan id tidak valid"})
	}

	var req togglePlanTaskRequest
	if err := c.Bind(&req); err != nil || req.Week <= 0 || req.Day <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "parameter week dan day wajib diisi"})
	}

	completed, err := h.planSvc.ToggleDayTask(c.Request().Context(), userID, planID, req.Week, req.Day)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"plan_id":   planID,
		"week":      req.Week,
		"day":       req.Day,
		"completed": completed,
	})
}
