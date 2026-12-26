package handler

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/username/engcoach/internal/repository"
)

type ProfileHandler struct {
	userRepo *repository.UserRepository
}

func NewProfileHandler(userRepo *repository.UserRepository) *ProfileHandler {
	return &ProfileHandler{userRepo: userRepo}
}

type ProfileStats struct {
	StreakDays    int    `json:"streak_days"`
	TotalPractice string `json:"total_practice"`
	WordsLearned  int    `json:"words_learned"`
}

type ExamGoalSummary struct {
	ExamName    string  `json:"exam_name"`
	CurrentBand float64 `json:"current_band"`
	TargetBand  float64 `json:"target_band"`
	ProgressPct int     `json:"progress_pct"`
	TargetDate  string  `json:"target_date"`
}

type ProfilePayload struct {
	User     *repository.UserFullProfile `json:"user"`
	Stats    ProfileStats                `json:"stats"`
	ExamGoal ExamGoalSummary             `json:"exam_goal"`
}

func (h *ProfileHandler) buildProfileData(c echo.Context) ProfilePayload {
	userID := extractUserID(c)
	emailCtx, _ := c.Get("email").(string)

	user, err := h.userRepo.GetUserFullProfile(c.Request().Context(), userID)
	if err != nil || user == nil {
		user = &repository.UserFullProfile{
			ID:                   userID,
			Name:                 "EngCoach Learner",
			Email:                emailCtx,
			EducationLevel:       "Kuliah",
			Level:                "Intermediate · B2",
			ReplyLang:            "mix",
			VoiceEnabled:         true,
			DailyReminderEnabled: true,
			DarkModeEnabled:      false,
		}
	}
	if user.Email == "" && emailCtx != "" {
		user.Email = emailCtx
	}
	if user.Name == "" && user.Email != "" {
		user.Name = strings.Split(user.Email, "@")[0]
	}

	return ProfilePayload{
		User: user,
		Stats: func() ProfileStats {
			lm := h.userRepo.GetUserLiveMetrics(c.Request().Context(), userID)
			return ProfileStats{
				StreakDays:    lm.StreakDays,
				TotalPractice: lm.TotalPractice,
				WordsLearned:  lm.WordsLearned,
			}
		}(),
		ExamGoal: func() ExamGoalSummary {
			d := h.userRepo.GetUserDashboardData(c.Request().Context(), userID)
			return ExamGoalSummary{
				ExamName:    d.ExamLabel,
				CurrentBand: d.CurrentBand,
				TargetBand:  d.TargetBand,
				ProgressPct: d.ProgressPct,
				TargetDate:  d.TargetDateLabel,
			}
		}(),
	}
}

// GET /profile (Protected HTML Page)
func (h *ProfileHandler) ShowProfilePage(c echo.Context) error {
	payload := h.buildProfileData(c)
	initial := "U"
	if len(payload.User.Name) > 0 {
		initial = strings.ToUpper(payload.User.Name[:1])
	} else if len(payload.User.Email) > 0 {
		initial = strings.ToUpper(payload.User.Email[:1])
	}

	return c.Render(http.StatusOK, "profile.html", map[string]any{
		"Title":       "Profile & Settings — EngCoach",
		"UserInitial": initial,
		"UserName":    payload.User.Name,
		"UserAvatar":  payload.User.AvatarURL,
		"StreakDays":  payload.Stats.StreakDays,
		"CurrentPath": "/profile",
		"User":        payload.User,
		"Stats":       payload.Stats,
		"ExamGoal":    payload.ExamGoal,
	})
}

// GET /api/profile (Protected JSON)
func (h *ProfileHandler) GetProfileAPI(c echo.Context) error {
	userID := extractUserID(c)
	ok := userID > 0
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
	return c.JSON(http.StatusOK, h.buildProfileData(c))
}

// PUT /api/profile/update (Protected multipart/form-data untuk edit nama, umur, jenjang sekolah, nama sekolah & foto profil)
func (h *ProfileHandler) UpdateProfile(c echo.Context) error {
	userID := extractUserID(c)
	ok := userID > 0
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	name := strings.TrimSpace(c.FormValue("name"))
	ageStr := strings.TrimSpace(c.FormValue("age"))
	eduLevel := strings.TrimSpace(c.FormValue("education_level"))
	schoolName := strings.TrimSpace(c.FormValue("school_name"))

	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "nama tidak boleh kosong"})
	}

	age, _ := strconv.Atoi(ageStr)
	if age < 0 || age > 120 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "umur tidak valid"})
	}

	avatarURL := ""
	fileHeader, err := c.FormFile("avatar")
	if err == nil && fileHeader != nil && fileHeader.Size > 0 {
		if fileHeader.Size > 5*1024*1024 {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "ukuran foto maksimal 5MB"})
		}

		ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
		switch ext {
		case ".jpg", ".jpeg", ".png", ".webp":
		default:
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "format foto harus JPG, PNG, atau WEBP"})
		}

		uploadDir := filepath.Join("web", "static", "uploads", "avatars")
		_ = os.MkdirAll(uploadDir, 0755)

		filename := fmt.Sprintf("user_%d_%d%s", userID, time.Now().Unix(), ext)
		dstPath := filepath.Join(uploadDir, filename)

		src, err := fileHeader.Open()
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal membaca file foto"})
		}
		defer src.Close()

		dst, err := os.Create(dstPath)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan file foto"})
		}
		defer dst.Close()

		if _, err := io.Copy(dst, src); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyalin file foto"})
		}

		avatarURL = "/static/uploads/avatars/" + filename
	}

	upd := repository.UserProfileDetailsUpdate{
		Name:           name,
		Age:            age,
		EducationLevel: eduLevel,
		SchoolName:     schoolName,
		AvatarURL:      avatarURL,
	}

	if err := h.userRepo.UpdateUserProfileDetails(c.Request().Context(), userID, upd); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal memperbarui profil: " + err.Error()})
	}

	updatedUser, _ := h.userRepo.GetUserFullProfile(c.Request().Context(), userID)
	return c.JSON(http.StatusOK, map[string]any{
		"status": "updated",
		"user":   updatedUser,
	})
}

// PUT /api/profile/settings (Protected JSON)
func (h *ProfileHandler) UpdateSettings(c echo.Context) error {
	userID := extractUserID(c)
	ok := userID > 0
	if !ok || userID == 0 {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	var req repository.UserSettingsUpdate
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "format settings tidak valid"})
	}

	if err := h.userRepo.UpdateUserSettings(c.Request().Context(), userID, req); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "gagal menyimpan pengaturan: " + err.Error()})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"status":   "updated",
		"settings": req,
	})
}

// POST /api/auth/logout
func (h *ProfileHandler) Logout(c echo.Context) error {
	cookie := new(http.Cookie)
	cookie.Name = "token"
	cookie.Value = ""
	cookie.Path = "/"
	cookie.HttpOnly = true
	cookie.Secure = isSecureCookie(c)
	cookie.SameSite = http.SameSiteLaxMode
	cookie.Expires = time.Unix(0, 0)
	cookie.MaxAge = -1
	c.SetCookie(cookie)

	return c.JSON(http.StatusOK, map[string]string{
		"status":   "logged_out",
		"redirect": "/login",
	})
}

func extractUserID(c echo.Context) int64 {
	raw := c.Get("user_id")
	switch v := raw.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case uint:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}
