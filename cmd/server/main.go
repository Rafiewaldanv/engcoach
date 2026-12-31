package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/username/engcoach/internal/handler"
	authmw "github.com/username/engcoach/internal/middleware"
	"github.com/username/engcoach/internal/repository"
	"github.com/username/engcoach/internal/service"
	"github.com/username/engcoach/internal/service/llm"
)

type TemplateRenderer struct {
	templates map[string]*template.Template
}

func NewTemplateRenderer() *TemplateRenderer {
	pages := []string{
		"index.html",
		"login.html",
		"register.html",
		"forgot.html",
		"reset.html",
		"dashboard.html",
		"chat.html",
		"daily.html",
		"practice.html",
		"exam.html",
		"exam_placement_result.html",
		"exam_plan.html",
		"exam_writing_list.html",
		"exam_writing.html",
		"exam_speaking.html",
		"exam_reading.html",
		"exam_listening.html",
		"exam_placement.html",
		"exam_mock.html",
		"reading.html",
		"listening.html",
		"speaking.html",
		"mock.html",
		"placement.html",
		"dictionary.html",
		"profile.html",
	}
	tmpls := make(map[string]*template.Template, len(pages))
	for _, page := range pages {
		tmpls[page] = template.Must(
			template.New("layout.html").
				Funcs(handler.TemplateFuncMap()).
				ParseFiles(
					"web/templates/layout.html",
					"web/templates/auth_parts.html",
					"web/templates/exam_speaking_result.html",
					"web/templates/exam_writing_result.html",
					"web/templates/"+page,
				),
		)
	}
	return &TemplateRenderer{templates: tmpls}
}

func (t *TemplateRenderer) Render(w io.Writer, name string, data interface{}, c echo.Context) error {
	tmpl, ok := t.templates[name]
	if !ok {
		return fmt.Errorf("template %s tidak ditemukan", name)
	}
	return tmpl.ExecuteTemplate(w, name, data)
}

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, relying on system environment variables")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL wajib diisi di .env")
	}

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if len(jwtSecret) < 32 || jwtSecret == "dev-secret-key-change-in-prod" || jwtSecret == "super-secret-jwt-key-change-in-production" {
		log.Fatal("JWT_SECRET wajib diisi minimal 32 karakter acak yang kuat (jangan gunakan nilai default)")
	}

	appURL := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_URL")), "/")
	if appURL == "" {
		appURL = "http://localhost:" + port
	}

	ctx := context.Background()
	dbPool, err := repository.NewPool(ctx, dbURL)
	if err != nil {
		log.Fatalf("Gagal terhubung ke database: %v", err)
	}
	defer dbPool.Close()
	log.Println("Berhasil terhubung ke PostgreSQL!")

	if err := repository.RunMigrations(ctx, dbPool, "migrations"); err != nil {
		log.Fatalf("Gagal menjalankan migrasi database: %v", err)
	}

	llmClient := llm.NewClient()
	dailyService := service.NewDailyService(dbPool)
	chatService := service.NewChatService(dbPool, llmClient, dailyService)
	practiceService := service.NewPracticeService(dbPool, llmClient, dailyService)
	dictService := service.NewDictionaryService(dbPool, llmClient)
	writingService := service.NewWritingService(dbPool, llmClient)
	speakingService := service.NewSpeakingService(dbPool, llmClient)
	studyPlanService := service.NewStudyPlanService(dbPool, llmClient)
	placementService := service.NewPlacementService(dbPool, llmClient, studyPlanService)

	e := echo.New()
	e.HideBanner = true

	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	e.Use(authmw.SecurityHeaders())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins:     []string{"http://localhost:" + port, "http://127.0.0.1:" + port},
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowHeaders:     []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization},
		AllowCredentials: true,
	}))

	e.Static("/static", "web/static")
	e.Renderer = NewTemplateRenderer()

	authHandler := &handler.AuthHandler{
		DB:        dbPool,
		JWTSecret: jwtSecret,
		AppURL:    appURL,
		Dev:       os.Getenv("APP_ENV") == "development",
		Mailer:    service.NewMailer(),
		Google: handler.GoogleOAuth{
			ClientID:     strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
			ClientSecret: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		},
	}
	jwtAuth := authmw.JWTAuth(jwtSecret, func(ctx context.Context, userID int64, issuedAt time.Time) (bool, error) {
		return repository.SessionValid(ctx, dbPool, userID, issuedAt)
	})
	pageHandler := &handler.PageHandler{
		DB: dbPool,
	}
	chatHandler := &handler.ChatHandler{
		ChatService: chatService,
	}
	dictHandler := &handler.DictionaryHandler{
		DictService: dictService,
	}
	dailyHandler := &handler.DailyHandler{
		DailyService: dailyService,
	}
	practiceHandler := &handler.PracticeHandler{
		Practice: practiceService,
	}
	examRepo := repository.NewExamRepository(dbPool)
	examHandler := handler.NewExamHandler(examRepo)
	writingHandler := handler.NewWritingHandler(writingService)
	speakingHandler := handler.NewSpeakingHandler(speakingService)
	placementHandler := handler.NewPlacementHandler(placementService, studyPlanService)
	userRepo := repository.NewUserRepository(dbPool)
	profileHandler := handler.NewProfileHandler(userRepo)

	// Public Frontend Routes
	e.GET("/", func(c echo.Context) error {
		return c.Render(http.StatusOK, "index.html", map[string]interface{}{
			"Title": "EngCoach — AI English & Exam Prep",
		})
	})
	e.GET("/login", authHandler.AuthPage("login.html", "Masuk — EngCoach"))
	e.GET("/register", authHandler.AuthPage("register.html", "Daftar — EngCoach"))
	e.GET("/forgot", authHandler.AuthPage("forgot.html", "Lupa password — EngCoach"))
	e.GET("/reset", authHandler.AuthPage("reset.html", "Password baru — EngCoach"))

	// Health Check
	e.GET("/health", func(c echo.Context) error {
		pingCtx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Second)
		defer cancel()

		dbStatus := "connected"
		if err := dbPool.Ping(pingCtx); err != nil {
			dbStatus = "disconnected"
		}

		return c.JSON(http.StatusOK, map[string]string{
			"status":   "ok",
			"database": dbStatus,
		})
	})

	// Auth API Routes
	authGroup := e.Group("/api/auth")
	authRateLimit := authmw.RateLimit(10, time.Minute)
	authGroup.POST("/register", authHandler.Register, authRateLimit)
	authGroup.POST("/login", authHandler.Login, authRateLimit)
	authGroup.POST("/forgot", authHandler.Forgot, authRateLimit)
	authGroup.POST("/reset", authHandler.Reset, authRateLimit)
	e.GET("/auth/google", authHandler.GoogleStart, authRateLimit)
	e.GET("/auth/google/callback", authHandler.GoogleCallback, authRateLimit)
	authGroup.POST("/logout", authHandler.Logout)
	authGroup.GET("/me", authHandler.Me, jwtAuth)

	// Protected App Pages & API Routes (wajib JWTAuth)
	protected := e.Group("", jwtAuth)
	aiRateLimit := authmw.RateLimit(20, time.Minute)

	// Core Pages
	protected.GET("/dashboard", pageHandler.Dashboard)
	protected.GET("/chat", pageHandler.Chat)
	protected.GET("/daily", pageHandler.Daily)
	protected.GET("/practice", pageHandler.Practice)
	protected.GET("/dictionary", pageHandler.Dictionary)
	protected.GET("/profile", profileHandler.ShowProfilePage)

	// Exam Pages & Question Bank
	protected.GET("/exam", pageHandler.Exam)
	protected.GET("/exam/writing", writingHandler.ListWritingPage)
	protected.GET("/exam/writing/:id", writingHandler.ShowWritingEditor)
	protected.GET("/exam/speaking", speakingHandler.ShowSpeakingHub)
	protected.GET("/exam/speaking/:part", speakingHandler.ShowSpeakingPart)
	protected.GET("/exam/placement", placementHandler.ShowPlacementPage)
	protected.GET("/exam/placement/result/:id", placementHandler.ShowPlacementResult)
	protected.GET("/exam/plan", placementHandler.ShowStudyPlanPage)
	handler.RegisterExamQuestionBank(protected, dbPool)

	// Exam & Study Plan APIs
	protected.GET("/api/exam/progress", examHandler.GetProgress)
	protected.POST("/api/exam/writing/submit", writingHandler.SubmitWriting, aiRateLimit)
	protected.POST("/api/exam/speaking/submit", speakingHandler.SubmitSpeaking, aiRateLimit)
	protected.GET("/api/exam/speaking/cue-cards", handler.GetSpeakingCueCards)
	protected.POST("/api/exam/speaking/evaluate", handler.EvaluateSpeaking, aiRateLimit)
	protected.POST("/api/exam/placement/start", placementHandler.StartPlacement, aiRateLimit)
	protected.POST("/api/exam/placement/answer", placementHandler.AnswerPlacement)
	protected.POST("/api/exam/plan/generate", placementHandler.GenerateStudyPlanAPI, aiRateLimit)
	protected.PATCH("/api/exam/plan/:id/toggle", placementHandler.ToggleStudyPlanTaskAPI)

	// Profile APIs
	protected.GET("/api/profile", profileHandler.GetProfileAPI)
	protected.PUT("/api/profile/settings", profileHandler.UpdateSettings)
	protected.PUT("/api/profile/update", profileHandler.UpdateProfile)
	protected.POST("/api/auth/logout", profileHandler.Logout)

	// Latihan harian (dengar, bicara, tulis, ulang)
	protected.GET("/api/practice/today", practiceHandler.Today)
	protected.POST("/api/practice", practiceHandler.Start, aiRateLimit)
	protected.POST("/api/practice/transcribe", practiceHandler.Transcribe, aiRateLimit)
	protected.POST("/api/practice/cards/:id", practiceHandler.Review)
	protected.POST("/api/practice/:id/check", practiceHandler.Answer(false))
	protected.POST("/api/practice/:id/feedback", practiceHandler.Answer(true), aiRateLimit)
	protected.POST("/api/practice/:id/complete", practiceHandler.Complete)

	// Chat, Dictionary & Daily APIs
	protected.POST("/api/chat/stream", chatHandler.Stream, aiRateLimit)
	protected.GET("/api/chat/history/:id", chatHandler.History)
	protected.GET("/api/dictionary", dictHandler.Lookup, aiRateLimit)
	protected.GET("/api/dictionary/list", dictHandler.ListSaved)
	protected.POST("/api/dictionary/save", dictHandler.SaveWord)
	protected.GET("/api/daily/today", dailyHandler.Today)
	protected.POST("/api/daily/complete", dailyHandler.Complete)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           e,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("EngCoach server running on port %s", port)
		if err := e.StartServer(srv); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server error: %v", err)
		}
	}()

	<-quit
	log.Println("Menerima sinyal shutdown, menutup koneksi aktif dengan aman...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := e.Shutdown(shutdownCtx); err != nil {
		log.Printf("Gagal graceful shutdown: %v", err)
	}
	log.Println("EngCoach server berhenti dengan bersih.")
}
