package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/model"
	"github.com/username/engcoach/internal/repository"
)

type PageHandler struct {
	DB *pgxpool.Pool
}

type DashboardStats struct {
	Streak          int
	ExchangesToday  int
	DailyGoal       int
	GrammarAccuracy int
	WordsLearned    int
}

func (h *PageHandler) loadUser(c echo.Context) (*model.User, error) {
	userID, ok := c.Get("user_id").(int64)
	if !ok || userID == 0 {
		return nil, echo.ErrUnauthorized
	}
	return repository.FindUserByID(c.Request().Context(), h.DB, userID)
}

func userInitial(email string) string {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return "U"
	}
	return strings.ToUpper(string(trimmed[0]))
}

func (h *PageHandler) basePageData(c echo.Context, title string, user *model.User) map[string]interface{} {
	userRepo := repository.NewUserRepository(h.DB)
	dash := userRepo.GetUserDashboardData(c.Request().Context(), user.ID)
	weekJSON, _ := json.Marshal(dash.WeekDays)

	return map[string]interface{}{
		"Title":        title,
		"User":         user,
		"UserInitial":  userInitial(user.Email),
		"CurrentPath":  c.Path(),
		"Dash":         dash,
		"WeekDaysJSON": string(weekJSON),
		"HeaderStreak": dash.Streak,
	}
}

// GET /dashboard
func (h *PageHandler) Dashboard(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}

	data := h.basePageData(c, "Dashboard — EngCoach", user)
	dash, _ := data["Dash"].(repository.UserDashboardSummary)
	data["Stats"] = DashboardStats{
		Streak:         dash.Streak,
		ExchangesToday: dash.ExchangesToday,
		DailyGoal:      dash.DailyGoal,
		WordsLearned:   dash.WordsLearned,
	}

	return c.Render(http.StatusOK, "dashboard.html", data)
}

// GET /chat
func (h *PageHandler) Chat(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}
	return c.Render(http.StatusOK, "chat.html", h.basePageData(c, "AI Roleplay Chat — EngCoach", user))
}

// GET /daily
func (h *PageHandler) Daily(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}
	return c.Render(http.StatusOK, "daily.html", h.basePageData(c, "Daily Practice — EngCoach", user))
}

// GET /exam
func (h *PageHandler) Exam(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}
	return c.Render(http.StatusOK, "exam.html", h.basePageData(c, "Exam Prep — EngCoach", user))
}

// GET /dictionary
func (h *PageHandler) Dictionary(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}
	return c.Render(http.StatusOK, "dictionary.html", h.basePageData(c, "Smart Dictionary — EngCoach", user))
}

// GET /profile
func (h *PageHandler) Profile(c echo.Context) error {
	user, err := h.loadUser(c)
	if err != nil {
		return c.Redirect(http.StatusFound, "/login")
	}
	return c.Render(http.StatusOK, "profile.html", h.basePageData(c, "Profile & Settings — EngCoach", user))
}
