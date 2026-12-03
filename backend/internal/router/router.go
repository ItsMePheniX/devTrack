package router

import (
	"fmt"

	"devtrack/internal/config"
	"devtrack/internal/database"
	"devtrack/internal/handlers"

	"github.com/gin-gonic/gin"
)

func Setup(cfg *config.Config, queries *database.Queries) (*gin.Engine, error) {
	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.Default()

	r.GET("/health", handlers.HealthCheck)

	authHandler, err := handlers.NewAuthHandler(queries, cfg)
	if err != nil {
		return nil, fmt.Errorf("create auth handler: %w", err)
	}

	v1 := r.Group("/api/v1")
	{
		authRoutes := v1.Group("/auth")
		{
			authRoutes.POST("/register", authHandler.Register)
			authRoutes.POST("/login", authHandler.Login)
		}
	}
	return r, nil
}
