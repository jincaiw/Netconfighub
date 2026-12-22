package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/netconfighub/netconfighub/internal/authclaim"
	"github.com/netconfighub/netconfighub/internal/model"
)

type authServiceImpl struct {
	adminService AdminService
	jwtSecret    string
	jwtExpire    time.Duration
}

func NewAuthService(adminService AdminService, jwtSecret string, jwtExpireHours int) AuthService {
	return &authServiceImpl{
		adminService: adminService,
		jwtSecret:    jwtSecret,
		jwtExpire:    time.Duration(jwtExpireHours) * time.Hour,
	}
}

func (s *authServiceImpl) Login(ctx context.Context, username, password string) (string, time.Time, error) {
	admin, err := s.adminService.Authenticate(ctx, username, password)
	if err != nil {
		return "", time.Time{}, err
	}
	return s.generateToken(admin, rand.Text())
}

func (s *authServiceImpl) Logout(ctx context.Context, sessionID string, expiresAt int64) error {
	// A concurrent refresh may have extended this login up to one lifetime.
	until := max(expiresAt, time.Now().Add(s.jwtExpire).Unix())
	return s.adminService.RevokeSession(ctx, sessionID, until)
}

func (s *authServiceImpl) RefreshToken(ctx context.Context, tokenString string) (string, time.Time, error) {
	claims, err := authclaim.Parse(tokenString, s.jwtSecret)
	if err != nil {
		return "", time.Time{}, err
	}
	admin, err := s.adminService.GetByID(ctx, claims.AdminID)
	if err != nil || admin.SessionVersion != claims.SessionVersion || !s.adminService.SessionValid(ctx, claims.AdminID, claims.Username, claims.SessionVersion, claims.ID) {
		return "", time.Time{}, fmt.Errorf("登录已失效，请重新登录")
	}
	return s.generateToken(admin, claims.ID)
}

func (s *authServiceImpl) InitAdmin(ctx context.Context, username, password string) (*model.Admin, error) {
	_, total, err := s.adminService.List(ctx, 0, 1)
	if err != nil {
		return nil, err
	}
	if total > 0 {
		return nil, fmt.Errorf("已存在管理员账户，无法初始化")
	}
	return s.adminService.Create(ctx, username, password)
}

func (s *authServiceImpl) ChangePassword(ctx context.Context, adminID uint, oldPassword, newPassword string) error {
	admin, err := s.adminService.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("用户不存在")
	}
	if _, err := s.adminService.Authenticate(ctx, admin.Username, oldPassword); err != nil {
		return fmt.Errorf("旧密码错误")
	}
	_, err = s.adminService.Update(ctx, adminID, admin.Username, &newPassword)
	return err
}

func (s *authServiceImpl) generateToken(admin *model.Admin, sessionID string) (string, time.Time, error) {
	now := time.Now().UTC().Truncate(time.Second)
	expiresAt := now.Add(s.jwtExpire)
	claims := &authclaim.Claims{
		SessionVersion: admin.SessionVersion,
		AdminID:        admin.ID,
		Username:       admin.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        sessionID,
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    "netconfighub",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(s.jwtSecret))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("生成 JWT Token 失败: %w", err)
	}
	return tokenString, expiresAt, nil
}
