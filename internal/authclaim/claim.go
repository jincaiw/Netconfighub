// Package authclaim hosts the JWT claim type in a neutral package so both
// middleware and service layers can depend on it without service importing
// middleware (which created an inverted dependency).
package authclaim

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/golang-jwt/jwt/v5"
)

// Claims is the shared JWT claim structure.
type Claims struct {
	SessionVersion uint64 `json:"session_version"`
	AdminID        uint   `json:"admin_id"`
	Username       string `json:"username"`
	jwt.RegisteredClaims
}

// Parse is shared between authenticated requests and refresh. Sessions issued
// before the introduction of jti retain their original expiry and can be revoked.
func Parse(value, secret string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(value, claims, func(*jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithIssuer("netconfighub"), jwt.WithIssuedAt())
	if err != nil || !token.Valid || claims.AdminID == 0 || claims.Username == "" {
		return nil, errors.New("无效或过期的 JWT Token")
	}
	if claims.ID == "" {
		sum := sha256.Sum256([]byte(value))
		claims.ID = hex.EncodeToString(sum[:])
	}
	return claims, nil
}
