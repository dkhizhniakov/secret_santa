package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"secret-santa/internal/config"
	"secret-santa/internal/database"
	"secret-santa/internal/handlers"
	"secret-santa/internal/middleware"
	"secret-santa/internal/storage"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"gorm.io/gorm"
)

func main() {
	// Load .env file if exists
	godotenv.Load()

	// Load configuration
	cfg := config.Load()

	// Connect to database
	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}

	// Run migrations
	if err := database.Migrate(db); err != nil {
		log.Fatal("Failed to run migrations:", err)
	}

	// Initialize S3 storage
	s3Storage, err := storage.NewS3Storage(
		cfg.AWSAccessKey,
		cfg.AWSSecretKey,
		cfg.AWSRegion,
		cfg.S3Bucket,
	)
	if err != nil {
		log.Fatal("Failed to initialize S3 storage:", err)
	}

	// Initialize WebSocket Hub с ключом шифрования
	hub := handlers.NewHub(db, cfg.EncryptionKey)
	go hub.Run()
	log.Println("WebSocket Hub started")

	// Setup Gin
	if cfg.Env == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.MaxMultipartMemory = 1 << 20 // larger avatar parts spill to temp files instead of RAM
	// Custom logger redacts token/code/state query params; Recovery keeps the process alive on panics
	r.Use(middleware.Logger(), gin.Recovery())

	// Trust only local proxies (не доверяем всем прокси)
	if err := r.SetTrustedProxies([]string{"127.0.0.1", "::1"}); err != nil {
		log.Fatal("Failed to set trusted proxies:", err)
	}

	// Security headers + global JSON body limit (uploads have their own limit)
	r.Use(middleware.SecurityHeaders())
	r.Use(middleware.MaxBody(1<<20, "/api/upload/"))

	// CORS
	r.Use(cors.New(cors.Config{
		AllowOrigins:     cfg.CorsOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		AllowCredentials: true,
	}))

	// Health check (with a cheap DB ping)
	r.GET("/health", healthHandler(db))
	r.GET("/api/health", healthHandler(db))

	// Initialize handlers
	h := handlers.New(db, cfg, s3Storage, hub)

	// API routes
	api := r.Group("/api")
	api.Use(middleware.RateLimit(300, 100)) // generous global limit per client IP

	authLimit := middleware.RateLimit(10, 20)  // auth/login/callback endpoints
	joinLimit := middleware.RateLimit(20, 20)  // join by invite code
	uploadLimit := middleware.RateLimit(10, 5) // avatar upload
	{
		// Auth routes (OAuth)
		auth := api.Group("/auth")
		{
			// Google OAuth
			auth.GET("/google", authLimit, h.GoogleLogin)
			auth.GET("/google/callback", authLimit, h.GoogleCallback)

			// VK ID Login
			auth.POST("/vk", authLimit, h.VKLogin)

			// Yandex OAuth
			auth.GET("/yandex", authLimit, h.YandexLogin)
			auth.GET("/yandex/callback", authLimit, h.YandexCallback)

			// Telegram Login
			auth.POST("/telegram", authLimit, h.TelegramLogin)

			// Current user
			auth.GET("/me", middleware.Auth(cfg.JWTSecret), h.Me)
			auth.POST("/logout", h.Logout)
		}

		// Protected routes
		protected := api.Group("")
		protected.Use(middleware.Auth(cfg.JWTSecret))
		{
			// Upload
			protected.POST("/upload/avatar", uploadLimit, h.UploadAvatar)

			// Profile
			protected.GET("/profile", h.GetProfile)
			protected.PUT("/profile", h.UpdateProfile)

			// Raffles
			protected.GET("/raffles", h.GetRaffles)
			protected.POST("/raffles", h.CreateRaffle)
			protected.GET("/raffles/:id", h.GetRaffle)
			protected.DELETE("/raffles/:id", h.DeleteRaffle)
			protected.POST("/raffles/:id/join", joinLimit, h.JoinRaffle)
			protected.POST("/raffles/:id/draw", h.DrawNames)
			protected.GET("/raffles/:id/my-assignment", h.GetMyAssignment)
			protected.DELETE("/raffles/:id/members/:memberId", h.RemoveMember)

			// Participant profile in raffle
			protected.GET("/raffles/:id/my-profile", h.GetMyProfile)
			protected.PUT("/raffles/:id/my-profile", h.UpdateMyProfile)
			protected.GET("/raffles/:id/my-giftee", h.GetMyGiftee)

			// Exclusions management (only for raffle owner)
			protected.GET("/raffles/:id/exclusions", h.GetExclusions)
			protected.POST("/raffles/:id/exclusions", h.CreateExclusion)
			protected.DELETE("/raffles/:id/exclusions/:exclusionId", h.DeleteExclusion)

			// Chat REST API (protected)
			protected.GET("/raffles/:id/chat/giftee", h.GetChatWithGiftee)
			protected.GET("/raffles/:id/chat/santa", h.GetChatWithSanta)
			protected.GET("/raffles/:id/chat/unread", h.GetUnreadCount)
		}

		// WebSocket endpoint (auth via query parameter, not middleware)
		api.GET("/raffles/:id/chat/ws", h.HandleWebSocket)
	}

	// Start server
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("Server starting on port %s", cfg.Port)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal("Failed to start server:", err)
	}
}

// healthHandler reports 200 when the database answers a ping within 2 seconds, else 503.
func healthHandler(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		sqlDB, err := db.DB()
		if err == nil {
			err = sqlDB.PingContext(ctx)
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
