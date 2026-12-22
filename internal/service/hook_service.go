package service

import (
	"context"
	"fmt"
	"log"
	"strings"

	hookExecutor "github.com/netconfighub/netconfighub/internal/hook"
	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/repository"
)

type HookService interface {
	Create(ctx context.Context, hook *model.Hook) (*model.Hook, error)
	GetByID(ctx context.Context, id uint) (*model.Hook, error)
	List(ctx context.Context, offset, limit int) ([]model.Hook, int64, error)
	Update(ctx context.Context, id uint, hook *model.Hook) (*model.Hook, error)
	Delete(ctx context.Context, id uint) error
	ExecuteHooks(ctx context.Context, event string, payload map[string]interface{})
}

type hookServiceImpl struct {
	hookRepo  repository.HookRepository
	hookSem   chan struct{}
	configDir string
}

func NewHookService(hookRepo repository.HookRepository, configDir string) HookService {
	return &hookServiceImpl{
		hookRepo:  hookRepo,
		configDir: configDir,
		hookSem:   make(chan struct{}, 10),
	}
}

func validateHook(h *model.Hook) error {
	if h.Type != "exec" && h.Type != "git_push" && h.Type != "webhook" {
		return fmt.Errorf("无效的 Hook 类型")
	}
	if strings.TrimSpace(h.Name) == "" || strings.TrimSpace(h.Events) == "" {
		return fmt.Errorf("Hook 名称及事件不能为空")
	}
	cfg, err := hookExecutor.ParseConfig(h.Config)
	if err != nil || h.Type == "webhook" && cfg.URL == "" || h.Type == "exec" && cfg.Command == "" || h.Type == "git_push" && cfg.Remote == "" {
		return fmt.Errorf("Hook 配置无效")
	}
	return nil
}

func (s *hookServiceImpl) Create(ctx context.Context, hook *model.Hook) (*model.Hook, error) {
	if err := validateHook(hook); err != nil {
		return nil, err
	}
	if err := s.hookRepo.Create(ctx, hook); err != nil {
		return nil, err
	}
	return s.hookRepo.FindByID(ctx, hook.ID)
}

func (s *hookServiceImpl) GetByID(ctx context.Context, id uint) (*model.Hook, error) {
	hook, err := s.hookRepo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("Hook 不存在")
	}
	return hook, nil
}

func (s *hookServiceImpl) List(ctx context.Context, offset, limit int) ([]model.Hook, int64, error) {
	return s.hookRepo.List(ctx, offset, limit)
}

func (s *hookServiceImpl) Update(ctx context.Context, id uint, hook *model.Hook) (*model.Hook, error) {
	existing, err := s.hookRepo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("Hook 不存在")
	}
	if err := validateHook(hook); err != nil {
		return nil, err
	}
	existing.Name = hook.Name
	existing.Type = hook.Type
	existing.Config = hook.Config
	existing.Enabled = hook.Enabled
	existing.Events = hook.Events
	if err := s.hookRepo.Update(ctx, existing); err != nil {
		return nil, err
	}
	return s.hookRepo.FindByID(ctx, id)
}

func (s *hookServiceImpl) Delete(ctx context.Context, id uint) error {
	if _, err := s.hookRepo.FindByID(ctx, id); err != nil {
		return fmt.Errorf("Hook 不存在")
	}
	return s.hookRepo.Delete(ctx, id)
}

func (s *hookServiceImpl) ExecuteHooks(ctx context.Context, event string, payload map[string]interface{}) {
	hooks, err := s.hookRepo.FindEnabledByEvent(ctx, event)
	if err != nil {
		return
	}
	for _, hook := range hooks {
		h := hook
		switch h.Type {
		case "exec":
			go func() {
				s.hookSem <- struct{}{}
				defer func() { <-s.hookSem }()
				defer func() {
					if r := recover(); r != nil {
						log.Printf("Exec Hook panic [hookID=%d]: %v", h.ID, r)
					}
				}()
				hookExecutor.ExecuteExecHook(h, payload)
			}()
		case "git_push":
			go func() {
				s.hookSem <- struct{}{}
				defer func() { <-s.hookSem }()
				defer func() {
					if r := recover(); r != nil {
						log.Printf("Git Push Hook panic [hookID=%d]: %v", h.ID, r)
					}
				}()
				if err := hookExecutor.ExecuteGitPushHook(h, s.configDir); err != nil {
					log.Printf("Git Push Hook 执行失败 [hookID=%d]: %v", h.ID, err)
				}
			}()
		case "webhook":
			go func() {
				s.hookSem <- struct{}{}
				defer func() { <-s.hookSem }()
				defer func() {
					if r := recover(); r != nil {
						log.Printf("Webhook Hook panic [hookID=%d]: %v", h.ID, r)
					}
				}()
				hookExecutor.ExecuteWebhookHook(h, payload)
			}()
		}
	}
}
