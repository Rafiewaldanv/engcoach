package main

import (
	"context"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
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
		"dashboard.html",
		"chat.html",
		"daily.html",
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
	tmpls := make(map[string]*template.Template)
	for _, page := range pages {
		tmpls[page] = template.Must(template.New("layout.html").Funcs(handler.TemplateFuncMap()).ParseFiles("web/templates/layout.html", "web/templates/exam_speaking_result.html", "web/templates/exam_writing_result.html", "web/templates/exam_speaking_result.html", "web/templates/exam_writing_result.html", "web/templates/"+page))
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

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		log.Fatal("JWT_SECRET wajib diisi di .env")
	}

	ctx := context.Background()
	dbPool, err := repository.NewPool(ctx, dbURL)
	if err != nil {
		log.Fatalf("Gagal terhubung ke database: %v", err)
	}
	defer dbPool.Close()
	log.Println("Berhasil terhubung ke PostgreSQL!")

	llmClient := llm.NewClient()
	dailyService := service.NewDailyService(dbPool)
	chatService := service.NewChatService(dbPool, llmClient, dailyService)
	dictService := service.NewDictionaryService(dbPool, llmClient)
	writingService := service.NewWritingService(dbPool, llmClient)
	speakingService := service.NewSpeakingService(dbPool, llmClient)
	studyPlanService := service.NewStudyPlanService(dbPool, llmClient)
	placementService := service.NewPlacementService(dbPool, llmClient, studyPlanService)

	e := echo.New()

	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins:     []string{"http://localhost:" + port, "http://127.0.0.1:" + port},
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions},
		AllowHeaders:     []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization},
		AllowCredentials: true,
	}))

	e.Static("/static", "web/static")
	e.Renderer = NewTemplateRenderer()

	authHandler := &handler.AuthHandler{
		DB:        dbPool,
		JWTSecret: jwtSecret,
	}
	pageHandler := &handler.PageHandler{
		DB: dbPool,
	}
	llmTestHandler := &handler.LLMTestHandler{
		LLM: llmClient,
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
			"Title": "EngCoach â€” AI English & Exam Prep",
		})
	})
	e.GET("/login", func(c echo.Context) error {
		return c.Render(http.StatusOK, "login.html", map[string]interface{}{
			"Title": "Masuk â€” EngCoach",
		})
	})
	e.GET("/register", func(c echo.Context) error {
		return c.Render(http.StatusOK, "register.html", map[string]interface{}{
			"Title": "Daftar â€” EngCoach",
		})
	})

	// Protected App Page Routes
	protectedPages := e.Group("", authmw.JWTAuth(jwtSecret))
	protectedPages.GET("/exam", examHandler.ShowExamPage)
	protectedPages.GET("/exam/writing", writingHandler.ListWritingPage)
	protectedPages.GET("/exam/writing/:id", writingHandler.ShowWritingEditor)
	protectedPages.POST("/api/exam/writing/submit", writingHandler.SubmitWriting)
	protectedPages.GET("/exam/speaking", speakingHandler.ShowSpeakingHub)
	protectedPages.GET("/exam/speaking/:part", speakingHandler.ShowSpeakingPart)
	protectedPages.POST("/api/exam/speaking/submit", speakingHandler.SubmitSpeaking)
	protectedPages.GET("/exam/placement", placementHandler.ShowPlacementPage)
	protectedPages.POST("/api/exam/placement/start", placementHandler.StartPlacement)
	protectedPages.POST("/api/exam/placement/answer", placementHandler.AnswerPlacement)
	protectedPages.GET("/exam/placement/result/:id", placementHandler.ShowPlacementResult)
	protectedPages.POST("/api/exam/plan/generate", placementHandler.GenerateStudyPlanAPI)
	protectedPages.GET("/exam/plan", placementHandler.ShowStudyPlanPage)
	protectedPages.GET("/api/profile", profileHandler.GetProfileAPI)
	protectedPages.PUT("/api/profile/settings", profileHandler.UpdateSettings)
	protectedPages.PUT("/api/profile/update", profileHandler.UpdateProfile)
	protectedPages.POST("/api/auth/logout", profileHandler.Logout)
	protectedPages.GET("/api/exam/progress", examHandler.GetProgress)
	protectedPages.GET("/dashboard", pageHandler.Dashboard)
	protectedPages.GET("/exam", examHandler.ShowExamPage)
	protectedPages.GET("/exam/writing", writingHandler.ListWritingPage)
	protectedPages.GET("/exam/writing/:id", writingHandler.ShowWritingEditor)
	protectedPages.POST("/api/exam/writing/submit", writingHandler.SubmitWriting)
	protectedPages.GET("/exam/speaking", speakingHandler.ShowSpeakingHub)
	protectedPages.GET("/exam/speaking/:part", speakingHandler.ShowSpeakingPart)
	protectedPages.POST("/api/exam/speaking/submit", speakingHandler.SubmitSpeaking)
	protectedPages.GET("/exam/placement", placementHandler.ShowPlacementPage)
	protectedPages.POST("/api/exam/placement/start", placementHandler.StartPlacement)
	protectedPages.POST("/api/exam/placement/answer", placementHandler.AnswerPlacement)
	protectedPages.GET("/exam/placement/result/:id", placementHandler.ShowPlacementResult)
	protectedPages.POST("/api/exam/plan/generate", placementHandler.GenerateStudyPlanAPI)
	protectedPages.GET("/exam/plan", placementHandler.ShowStudyPlanPage)
	protectedPages.GET("/api/profile", profileHandler.GetProfileAPI)
	protectedPages.PUT("/api/profile/settings", profileHandler.UpdateSettings)
	protectedPages.PUT("/api/profile/update", profileHandler.UpdateProfile)
	protectedPages.POST("/api/auth/logout", profileHandler.Logout)
	protectedPages.GET("/api/exam/progress", examHandler.GetProgress)
	protectedPages.GET("/chat", pageHandler.Chat)
	protectedPages.GET("/exam", examHandler.ShowExamPage)
	protectedPages.GET("/exam/writing", writingHandler.ListWritingPage)
	protectedPages.GET("/exam/writing/:id", writingHandler.ShowWritingEditor)
	protectedPages.POST("/api/exam/writing/submit", writingHandler.SubmitWriting)
	protectedPages.GET("/exam/speaking", speakingHandler.ShowSpeakingHub)
	protectedPages.GET("/exam/speaking/:part", speakingHandler.ShowSpeakingPart)
	protectedPages.POST("/api/exam/speaking/submit", speakingHandler.SubmitSpeaking)
	protectedPages.GET("/exam/placement", placementHandler.ShowPlacementPage)
	protectedPages.POST("/api/exam/placement/start", placementHandler.StartPlacement)
	protectedPages.POST("/api/exam/placement/answer", placementHandler.AnswerPlacement)
	protectedPages.GET("/exam/placement/result/:id", placementHandler.ShowPlacementResult)
	protectedPages.POST("/api/exam/plan/generate", placementHandler.GenerateStudyPlanAPI)
	protectedPages.GET("/exam/plan", placementHandler.ShowStudyPlanPage)
	protectedPages.GET("/api/profile", profileHandler.GetProfileAPI)
	protectedPages.PUT("/api/profile/settings", profileHandler.UpdateSettings)
	protectedPages.PUT("/api/profile/update", profileHandler.UpdateProfile)
	protectedPages.POST("/api/auth/logout", profileHandler.Logout)
	protectedPages.GET("/api/exam/progress", examHandler.GetProgress)
	protectedPages.GET("/daily", pageHandler.Daily)
	protectedPages.GET("/exam", pageHandler.Exam)
	protectedPages.GET("/dictionary", pageHandler.Dictionary)
	protectedPages.GET("/profile", profileHandler.ShowProfilePage)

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
	authGroup.POST("/register", authHandler.Register)
	authGroup.POST("/login", authHandler.Login)
	authGroup.POST("/logout", authHandler.Logout)
	authGroup.GET("/me", authHandler.Me, authmw.JWTAuth(jwtSecret))

	// LLM Test Route
	e.POST("/api/llm/ping", llmTestHandler.Ping)

	// Protected Chat API Routes
	chatGroup := e.Group("/api/chat", authmw.JWTAuth(jwtSecret))
	chatGroup.POST("/stream", chatHandler.Stream)
	chatGroup.GET("/history/:id", chatHandler.History)

	// Protected Dictionary API Route
	e.GET("/api/dictionary", dictHandler.Lookup, authmw.JWTAuth(jwtSecret))

	// Protected Daily Practice API Routes
	dailyGroup := e.Group("/api/daily", authmw.JWTAuth(jwtSecret))
	dailyGroup.GET("/today", dailyHandler.Today)
	dailyGroup.POST("/complete", dailyHandler.Complete)

	// Protected IELTS Speaking Cue Cards Proxy (YoushowIELTS MCP)
	speakingGroup := e.Group("/api/exam/speaking", authmw.JWTAuth(jwtSecret))
	speakingGroup.GET("/cue-cards", handler.GetSpeakingCueCards)
	speakingGroup.POST("/evaluate", handler.EvaluateSpeaking)

	log.Printf("EngCoach server running on port %s", port)
	handler.RegisterResilientFixes(e)
	handler.RegisterExamQuestionBank(e)
	e.Logger.Fatal(e.Start(":" + port))
}
