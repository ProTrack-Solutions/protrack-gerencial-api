package middleware

import (
	"net/http"
	"strings"

	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/cache"
	"github.com/ProTrack-Solutions/protrack-api/internal/auth/adapters/jwt"
	"github.com/gin-gonic/gin"
)

func PlatformAuthMiddleware(jwtManager *jwt.JWTManager, blacklist *cache.TokenBlacklist) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenString := platformToken(c)
		if tokenString == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			c.Abort()
			return
		}

		claims, err := jwtManager.ValidateToken(tokenString)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			c.Abort()
			return
		}

		// Token do web/app não abre o painel da plataforma
		if claims.AudienceValue() != jwt.AudiencePlatform {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			c.Abort()
			return
		}

		isBlacklisted, err := blacklist.IsTokenBlacklisted(c.Request.Context(), claims.TokenKey())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			c.Abort()
			return
		}
		if isBlacklisted {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "token revoked"})
			c.Abort()
			return
		}

		// Admin desativado pelo painel perde o acesso na hora, sem esperar o token expirar
		disabled, err := blacklist.IsPlatformAdminDisabled(c.Request.Context(), claims.Subject)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			c.Abort()
			return
		}
		if disabled {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "admin disabled"})
			c.Abort()
			return
		}

		c.Set("sub", claims.Subject)
		c.Set("role", claims.Role)
		c.Next()
	}
}

// platformToken lê o token do painel no header Authorization (Bearer), usado
// pelo protrack-adm-web, que chama a API do servidor Next.js; sem header, cai
// no cookie platform_access_token definido pelo login.
func platformToken(c *gin.Context) string {
	if auth := c.GetHeader("Authorization"); auth != "" {
		if token, ok := strings.CutPrefix(auth, "Bearer "); ok {
			return token
		}
		return ""
	}
	token, _ := c.Cookie("platform_access_token")
	return token
}
