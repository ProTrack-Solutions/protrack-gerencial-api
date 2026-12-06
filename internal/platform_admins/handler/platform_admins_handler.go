package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/ProTrack-Solutions/protrack-api/internal/config"
	"github.com/ProTrack-Solutions/protrack-api/internal/platform_admins/domain"
	"github.com/ProTrack-Solutions/protrack-api/internal/platform_admins/service"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	service     *service.Service
	rateLimiter *cache.RateLimiter
	cfg         *config.Config
	jwtManager  *jwt.JWTManager
	blacklist   *cache.TokenBlacklist
}

func NewHandler(service *service.Service, cfg *config.Config, rateLimiter *cache.RateLimiter, jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist) *Handler {
	return &Handler{
		service:     service,
		rateLimiter: rateLimiter,
		cfg:         cfg,
		jwtManager:  jwtManager,
		blacklist:   blacklist,
	}
}

const refreshCookieTTL = 7 * 24 * 60 * 60 // validade do refresh token, em segundos

func (h *Handler) setTokenCookies(c *gin.Context, resp *domain.LoginResponse) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("platform_access_token", resp.AccessToken, int(resp.ExpiresIn), "/", "", h.cfg.IsProduction, true)
	c.SetCookie("platform_refresh_token", resp.RefreshToken, refreshCookieTTL, "/", "", h.cfg.IsProduction, true)
}

func (h *Handler) clearTokenCookies(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("platform_access_token", "", -1, "/", "", h.cfg.IsProduction, true)
	c.SetCookie("platform_refresh_token", "", -1, "/", "", h.cfg.IsProduction, true)
}

// refreshTokenFrom lê o refresh token do corpo ({"refresh_token": "..."}, usado
// pelo protrack-adm-web, que chama do servidor) ou do cookie do login.
func refreshTokenFrom(c *gin.Context) string {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if c.Request.ContentLength != 0 {
		_ = c.ShouldBindJSON(&req)
	}
	if req.RefreshToken != "" {
		return req.RefreshToken
	}
	token, _ := c.Cookie("platform_refresh_token")
	return token
}

// Refresh godoc
// @Summary  Renova a sessão do painel (refresh token de uso único)
// @Tags     platform
// @Accept   json
// @Success  200 {object} map[string]string "tokens nos cookies platform_access_token/platform_refresh_token"
// @Failure  401 {object} map[string]string
// @Router   /auth/platform/refresh [post]
func (h *Handler) Refresh(c *gin.Context) {
	refreshToken := refreshTokenFrom(c)
	if refreshToken == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}
	claims, err := h.jwtManager.ValidateToken(refreshToken)
	if err != nil || claims.AudienceValue() != jwt.AudiencePlatform {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}

	ctx := c.Request.Context()
	if revoked, err := h.blacklist.IsRefreshBlacklisted(ctx, claims.TokenKey()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	} else if revoked {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}
	if disabled, err := h.blacklist.IsPlatformAdminDisabled(ctx, claims.Subject); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	} else if disabled {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin disabled"})
		return
	}

	// Uso único com tolerância: renovações simultâneas recebem o mesmo par novo
	raw, err := h.blacklist.RefreshOnce(ctx, claims.TokenKey(), time.Until(claims.ExpiresAt.Time), func() ([]byte, error) {
		resp, err := h.service.Refresh(ctx, refreshToken)
		if err != nil {
			return nil, err
		}
		return json.Marshal(resp)
	})
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}
	var resp domain.LoginResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	h.setTokenCookies(c, &resp)
	c.JSON(http.StatusOK, gin.H{"message": "token refreshed"}) // sem tokens no body, igual ao login
}

// Logout godoc
// @Summary  Encerra a sessão do painel (revoga o access token e o refresh token)
// @Tags     platform
// @Accept   json
// @Success  200 {object} map[string]string
// @Router   /auth/platform/logout [post]
func (h *Handler) Logout(c *gin.Context) {
	ctx := c.Request.Context()

	accessToken := ""
	if auth := c.GetHeader("Authorization"); auth != "" {
		accessToken, _ = strings.CutPrefix(auth, "Bearer ")
	} else {
		accessToken, _ = c.Cookie("platform_access_token")
	}
	if accessToken != "" {
		if claims, err := h.jwtManager.ValidateToken(accessToken); err == nil && claims.AudienceValue() == jwt.AudiencePlatform {
			if ttl := time.Until(claims.ExpiresAt.Time); ttl > 0 {
				_ = h.blacklist.AddToken(ctx, claims.TokenKey(), ttl)
			}
		}
	}

	if refreshToken := refreshTokenFrom(c); refreshToken != "" {
		if claims, err := h.jwtManager.ValidateToken(refreshToken); err == nil && claims.AudienceValue() == jwt.AudiencePlatform {
			if ttl := time.Until(claims.ExpiresAt.Time); ttl > 0 {
				_ = h.blacklist.AddRefreshToken(ctx, claims.TokenKey(), ttl)
			}
		}
	}

	h.clearTokenCookies(c)
	c.JSON(http.StatusOK, gin.H{"message": "logged out"})
}

func (h *Handler) Login(c *gin.Context) {
	var req domain.LoginRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	allowed, err := h.rateLimiter.Allow(c.Request.Context(), "platform_login:"+req.Email, 5, time.Minute*15)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	if !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many attempts, try again later"})
		return
	}

	response, err := h.service.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	h.setTokenCookies(c, response)

	c.JSON(http.StatusOK, gin.H{"message": "login successful"}) // sem tokens no body
}
