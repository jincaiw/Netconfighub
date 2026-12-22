package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/repository"
	"github.com/netconfighub/netconfighub/internal/sanitizer"
)

type deviationServiceImpl struct {
	san           *sanitizer.Sanitizer
	deviationRepo repository.DeviationRepository
}

func NewDeviationService(deviationRepo repository.DeviationRepository, mask ...*sanitizer.Sanitizer) DeviationService {
	s := &deviationServiceImpl{deviationRepo: deviationRepo}
	if len(mask) > 0 {
		s.san = mask[0]
	}
	return s
}

func maskDeviations(san *sanitizer.Sanitizer, rows []model.Deviation) {
	if san == nil {
		return
	}
	for i := range rows {
		rows[i].DiffContent = san.Sanitize(rows[i].DiffContent)
		rows[i].Baseline.Content = san.Sanitize(rows[i].Baseline.Content)
	}
}

func (s *deviationServiceImpl) Create(ctx context.Context, deviation *model.Deviation) error {
	return s.deviationRepo.Create(ctx, deviation)
}

func (s *deviationServiceImpl) GetByID(ctx context.Context, id uint) (*model.Deviation, error) {
	deviation, err := s.deviationRepo.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("偏差记录不存在")
	}
	rows := []model.Deviation{*deviation}
	maskDeviations(s.san, rows)
	return &rows[0], nil
}

func (s *deviationServiceImpl) List(ctx context.Context, baselineID *uint, deviceID *uint, offset, limit int) ([]model.Deviation, int64, error) {
	rows, total, err := s.list(ctx, baselineID, deviceID, offset, limit)
	maskDeviations(s.san, rows)
	return rows, total, err
}

func (s *deviationServiceImpl) list(ctx context.Context, baselineID, deviceID *uint, offset, limit int) ([]model.Deviation, int64, error) {
	if deviceID != nil && baselineID != nil {
		return s.deviationRepo.FindByDeviceIDAndBaselineID(ctx, *deviceID, *baselineID, offset, limit)
	}
	if deviceID != nil {
		return s.deviationRepo.FindByDeviceID(ctx, *deviceID, offset, limit)
	}
	return s.deviationRepo.List(ctx, baselineID, offset, limit)
}

func (s *deviationServiceImpl) GetByDeviceID(ctx context.Context, deviceID uint) ([]model.Deviation, error) {
	deviations, _, err := s.List(ctx, nil, &deviceID, 0, 1000)
	if err != nil {
		return nil, err
	}
	return deviations, nil
}

func (s *deviationServiceImpl) ExportDeviations(ctx context.Context, deviceID, baselineID *uint) ([]byte, error) {
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	writer.Write([]string{"device_name", "baseline_scope", "diff_content", "detected_at"})
	for offset := 0; ; {
		deviations, total, err := s.List(ctx, baselineID, deviceID, offset, 500)
		if err != nil {
			return nil, fmt.Errorf("查询偏差列表失败: %w", err)
		}
		for _, d := range deviations {
			writer.Write([]string{d.BackupTask.Device.Name, string(d.Baseline.Scope), d.DiffContent, d.DetectedAt.Format(time.RFC3339Nano)})
		}
		offset += len(deviations)
		if len(deviations) == 0 || int64(offset) >= total {
			break
		}
	}
	writer.Flush()
	return buf.Bytes(), writer.Error()
}
