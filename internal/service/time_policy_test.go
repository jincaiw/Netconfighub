package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/repository"
	"github.com/netconfighub/netconfighub/internal/sanitizer"
)

func TestPolicyReloadAndAtomicValidation(t *testing.T) {
	ctx := context.Background()
	db := setupIngestTestDB(t)
	if err := db.AutoMigrate(&model.SystemConfig{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewConfigRepository(db)
	defaults := sanitizer.SanitizeConfig{Enabled: true, MaskPasswords: true}
	san := sanitizer.NewSanitizer(defaults)
	svc, err := NewRuntimeConfigService(repo, "30m", defaults, san)
	if err != nil {
		t.Fatal(err)
	}
	if svc.DefaultInterval() != 30*time.Minute || strings.Contains(san.Sanitize("password sample"), "sample") {
		t.Fatal("defaults not active")
	}
	called := 0
	svc.OnScheduleChange(func() { called++ })
	if err := svc.SetMany(ctx, map[string]string{"backup_interval": "2s", "sanitize.enabled": "maybe"}); !errors.Is(err, ErrInvalidSetting) {
		t.Fatalf("invalid batch %v", err)
	}
	if v, _ := repo.List(ctx); len(v) > 0 || called != 0 {
		t.Fatal("partially committed invalid batch")
	}
	if err := svc.SetMany(ctx, map[string]string{"backup_interval": "2s", "sanitize.enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	if svc.DefaultInterval() != 2*time.Second || called != 1 || san.Sanitize("password sample") != "password sample" {
		t.Fatal("runtime policy not applied")
	}
	reloaded, err := NewRuntimeConfigService(repo, "30m", defaults, san)
	if err != nil || reloaded.DefaultInterval() != 2*time.Second || san.Sanitize("password sample") != "password sample" {
		t.Fatal("persisted settings lost")
	}
	if v, err := reloaded.Get(ctx, "sanitize.mask_passwords"); err != nil || v != "true" {
		t.Fatal("missing defaults")
	}
	if err := reloaded.Set(ctx, "sanitize.enabled", "true"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(san.Sanitize("password sample"), "sample") {
		t.Fatal("mask not re-enabled")
	}
	if err := reloaded.Set(ctx, "backup_interval", "0"); !errors.Is(err, ErrInvalidSetting) {
		t.Fatal("zero interval allowed")
	}
	if v, err := reloaded.List(ctx); err != nil || len(v) != 5 {
		t.Fatalf("incomplete settings %v, %v", v, err)
	}
}

func TestTokenExpiryBoundaries(t *testing.T) {
	ctx := context.Background()
	db := setupIngestTestDB(t)
	if err := db.AutoMigrate(&model.APIToken{}); err != nil {
		t.Fatal(err)
	}
	svc := NewAPITokenService(repository.NewAPITokenRepository(db))
	for _, bad := range []any{time.Now().Add(-time.Second), false, 123, "not a date", "", "2026-12-21T13:00"} {
		if _, _, err := svc.Create(ctx, 1, "test", bad); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("bad expiry %v allowed %v", bad, err)
		}
	}
	expires := time.Now().Add(3 * time.Hour).Truncate(time.Millisecond).In(time.FixedZone("UTC+8", 28800))
	token, raw, err := svc.Create(ctx, 1, "test", expires.Format(time.RFC3339Nano))
	if err != nil || !token.ExpiresAt.Equal(expires) {
		t.Fatalf("expiry %v %v", token, err)
	}
	loaded, err := svc.GetByToken(ctx, raw)
	if err != nil || loaded.ExpiredAt(expires.Add(-time.Nanosecond)) || !loaded.ExpiredAt(expires.UTC()) || !loaded.ExpiredAt(expires.Add(time.Second)) {
		t.Fatal("wrong expiry boundary")
	}
	perpetual, _, err := svc.Create(ctx, 1, "perpetual", nil)
	if err != nil || perpetual.ExpiredAt(expires) {
		t.Fatal("unexpected expiry")
	}
}
