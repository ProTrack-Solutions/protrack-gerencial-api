package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord"
	"github.com/ProTrack-Solutions/protrack-api/internal/logger/discord/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/worker"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

// Handler expõe o disparo manual dos workers para administradores da plataforma.
type Handler struct {
	runner     *worker.Runner
	jwtManager *jwt.JWTManager
	blacklist  *cache.TokenBlacklist
	discordLog *discord.DiscordLogger
}

func NewHandler(runner *worker.Runner, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist, discordLog *discord.DiscordLogger) *Handler {
	return &Handler{
		runner:     runner,
		jwtManager: jwtManager,
		blacklist:  blacklist,
		discordLog: discordLog,
	}
}

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	admin := r.Group("/admin/workers", middleware.PlatformAuthMiddleware(h.jwtManager, h.blacklist))
	admin.GET("", h.ListJobs)
	admin.POST("/:job/run", h.RunJob)
}

// ListJobs godoc
// @Summary      Lista os workers que podem ser disparados manualmente
// @Tags         admin-workers
// @Produce      json
// @Success      200  {object}  map[string][]string
// @Failure      401  {object}  map[string]string
// @Router       /admin/workers [get]
func (h *Handler) ListJobs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"jobs": h.runner.Names()})
}

// RunJob godoc
// @Summary      Executa um worker agora e espera terminar
// @Tags         admin-workers
// @Produce      json
// @Param        job  path      string  true  "Nome do job (overdue-sales, bills-payable-overdue, low-stock)"
// @Success      200  {object}  worker.JobResult
// @Failure      401  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /admin/workers/{job}/run [post]
func (h *Handler) RunJob(c *gin.Context) {
	name := c.Param("job")
	adminID := c.GetString("sub")

	log.Info().Str("job", name).Str("admin_id", adminID).Msg("Worker disparado manualmente")
	h.discordLog.Send(domain.LevelInfo, "Worker disparado manualmente", fmt.Sprintf("job: %s, admin_id: %s", name, adminID))

	// Desligado do request: se o cliente desconectar, o job termina mesmo assim
	ctx := context.WithoutCancel(c.Request.Context())
	started := time.Now()

	result, err := h.runner.Run(ctx, name)
	switch {
	case errors.Is(err, worker.ErrJobNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "jobs": h.runner.Names()})
	case errors.Is(err, worker.ErrJobRunning):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusOK, gin.H{
			"job":         name,
			"summary":     result.Summary,
			"duration_ms": time.Since(started).Milliseconds(),
		})
	}
}
