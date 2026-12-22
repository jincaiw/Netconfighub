package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/netconfighub/netconfighub/internal/authclaim"
	"github.com/netconfighub/netconfighub/internal/repository"
)

// Claims is kept as an alias for backwards compatibility; the canonical type
// now lives in the neutral authclaim package.
type Claims = authclaim.Claims

type SessionChecker interface {
	SessionValid(ctx context.Context, id uint, username string, version uint64, sessionID string) bool
}

func JWTAuth(jwtSecret string, checker SessionChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code": 401, "message": "缺少 Authorization 头部", "data": nil,
			})
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code": 401, "message": "Authorization 头部格式错误，应为 Bearer <token>", "data": nil,
			})
			return
		}

		claims, err := authclaim.Parse(parts[1], jwtSecret)
		if err != nil || checker == nil || !checker.SessionValid(c.Request.Context(), claims.AdminID, claims.Username, claims.SessionVersion, claims.ID) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "无效或过期的 JWT Token", "data": nil})
			return
		}
		c.Set("session_id", claims.ID)
		c.Set("session_exp", claims.ExpiresAt.Unix())
		c.Set("admin_id", claims.AdminID)
		c.Set("username", claims.Username)
		c.Set("auth_type", "jwt")
		c.Next()
	}
}

func APITokenAuth(tokenRepo repository.APITokenRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code": 401, "message": "缺少 Authorization 头部", "data": nil,
			})
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code": 401, "message": "Authorization 头部格式错误，应为 Bearer <token>", "data": nil,
			})
			return
		}

		tokenStr := parts[1]
		hash := sha256.Sum256([]byte(tokenStr))
		tokenHash := hex.EncodeToString(hash[:])

		apiToken, err := tokenRepo.FindByTokenHash(c.Request.Context(), tokenHash)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code": 401, "message": "无效的 API Token", "data": nil,
			})
			return
		}

		if apiToken.ExpiredAt(time.Now()) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"code": 401, "message": "API Token 已过期", "data": nil,
			})
			return
		}

		if err := tokenRepo.UpdateLastUsed(c.Request.Context(), apiToken.ID); err != nil {
			log.Printf("更新 API Token 最后使用时间失败 [tokenID=%d]: %v", apiToken.ID, err)
		}

		c.Set("admin_id", apiToken.AdminID)
		c.Set("auth_type", "api_token")
		c.Set("token_id", apiToken.ID)
		c.Next()
	}
}
