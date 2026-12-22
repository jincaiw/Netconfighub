package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/netconfighub/netconfighub/internal/config"
	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/repository"
	"github.com/netconfighub/netconfighub/internal/sanitizer"
)

var ErrInvalidSetting = errors.New("配置无效")

type ConfigService interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	SetMany(ctx context.Context, values map[string]string) error
	List(ctx context.Context) ([]model.SystemConfig, error)
}

type RuntimeConfigService struct {
	configRepo repository.ConfigRepository
	mu         sync.RWMutex
	values     map[string]string
	san        *sanitizer.Sanitizer
	wake       func()
	interval   time.Duration
}

func NewConfigService(repo repository.ConfigRepository) ConfigService {
	return &RuntimeConfigService{configRepo: repo}
}

// YAML supplies defaults. Only valid persistent overrides take precedence.
func NewRuntimeConfigService(repo repository.ConfigRepository, interval string, policy sanitizer.SanitizeConfig, san *sanitizer.Sanitizer) (*RuntimeConfigService, error) {
	s := &RuntimeConfigService{configRepo: repo, san: san, values: map[string]string{
		"backup_interval":              interval,
		"sanitize.enabled":             strconv.FormatBool(policy.Enabled),
		"sanitize.mask_passwords":      strconv.FormatBool(policy.MaskPasswords),
		"sanitize.mask_snmp_community": strconv.FormatBool(policy.MaskSNMPCommunity),
		"sanitize.mask_enable_secret":  strconv.FormatBool(policy.MaskEnableSecret),
	}}
	if _, err := config.BackupInterval(interval); err != nil {
		return nil, err
	}
	rows, err := repo.List(context.Background())
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, known := s.values[row.Key]; !known {
			continue
		}
		if err := validateSetting(row.Key, row.Value); err != nil {
			log.Printf("忽略无效配置项 %s，使用默认值", row.Key)
			continue
		}
		s.values[row.Key] = row.Value
	}
	s.apply()
	return s, nil
}
func (s *RuntimeConfigService) OnScheduleChange(wake func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wake = wake
}
func (s *RuntimeConfigService) DefaultInterval() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.interval
}
func (s *RuntimeConfigService) apply() {
	s.interval, _ = config.BackupInterval(s.values["backup_interval"])
	if s.san != nil {
		s.san.Update(sanitizer.SanitizeConfig{
			Enabled:           s.values["sanitize.enabled"] == "true",
			MaskPasswords:     s.values["sanitize.mask_passwords"] == "true",
			MaskSNMPCommunity: s.values["sanitize.mask_snmp_community"] == "true",
			MaskEnableSecret:  s.values["sanitize.mask_enable_secret"] == "true",
		})
	}
}
func validateSetting(k, v string) error {
	if strings.TrimSpace(k) == "" || len(k) > 128 || len(v) > 1024 {
		return fmt.Errorf("%w，配置项名称或长度不合法", ErrInvalidSetting)
	}
	switch k {
	case "backup_interval":
		if _, err := config.BackupInterval(v); err != nil {
			return fmt.Errorf("%w，%v", ErrInvalidSetting, err)
		}
	case "sanitize.enabled", "sanitize.mask_passwords", "sanitize.mask_snmp_community", "sanitize.mask_enable_secret":
		if v != "true" && v != "false" {
			return fmt.Errorf("%w，%s 应为 true 或 false", ErrInvalidSetting, k)
		}
	}
	return nil
}

func (s *RuntimeConfigService) Get(ctx context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return s.configRepo.Get(ctx, key)
}
func (s *RuntimeConfigService) Set(ctx context.Context, key, value string) error {
	return s.SetMany(ctx, map[string]string{key: value})
}
func (s *RuntimeConfigService) SetMany(ctx context.Context, values map[string]string) error {
	if len(values) == 0 || len(values) > 100 {
		return ErrInvalidSetting
	}
	for k, v := range values {
		if err := validateSetting(k, v); err != nil {
			return err
		}
	}
	s.mu.Lock()
	if err := s.configRepo.SetMany(ctx, values); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.values != nil {
		for key, v := range values {
			if _, ok := s.values[key]; ok {
				s.values[key] = v
			}
		}
		s.apply()
	}
	wake := s.wake
	s.mu.Unlock()
	if _, ok := values["backup_interval"]; ok && wake != nil {
		wake()
	}
	return nil
}
func (s *RuntimeConfigService) List(ctx context.Context) ([]model.SystemConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.configRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	missing := maps.Clone(s.values)
	for i, row := range rows {
		if v, ok := missing[row.Key]; ok {
			rows[i].Value = v
			delete(missing, row.Key)
		}
	}
	for k, v := range missing {
		rows = append(rows, model.SystemConfig{Key: k, Value: v})
	}
	return rows, nil
}
