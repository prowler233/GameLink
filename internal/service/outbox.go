package service

import (
	"context"
	"encoding/json"
	"time"

	"gamelink/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const EventChannel = "gl:events"

func (s *Service) DispatchOnce(ctx context.Context) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []model.Outbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("delivered_at IS NULL").Order("id").Limit(50).Find(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if row.Type == "scores.updated" {
				var stats []model.GameStat
				if err := json.Unmarshal([]byte(row.Payload), &stats); err != nil {
					return err
				}
				if err := s.projectStats(ctx, stats); err != nil {
					return err
				}
			}
			var targets []uint64
			if err := json.Unmarshal([]byte(row.Targets), &targets); err != nil {
				return err
			}
			d := Dispatch{Targets: targets, Event: Event{ID: row.EventID, Type: row.Type, Data: json.RawMessage(row.Payload), OccurredAt: row.CreatedAt}}
			body, err := json.Marshal(d)
			if err != nil {
				return err
			}
			if err = s.Redis.Publish(ctx, EventChannel, body).Err(); err != nil {
				return err
			}
			if err = tx.Model(&row).Update("delivered_at", time.Now().UTC()).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) RunMatchWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			workCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := s.MatchOnce(workCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				s.Log.Error("match worker", "error", err)
			}
		}
	}
}
func (s *Service) RunOutboxWorker(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	cleanup := time.NewTicker(time.Hour)
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			workCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.DispatchOnce(workCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				s.Log.Error("outbox retry scheduled", "error", err)
			}
		case <-cleanup.C:
			// Retain a day of delivered events for diagnosis; pending rows never expire.
			if err := s.DB.WithContext(ctx).Where("delivered_at < ?", time.Now().UTC().Add(-24*time.Hour)).Limit(10000).Delete(&model.Outbox{}).Error; err != nil {
				s.Log.Warn("outbox cleanup", "error", err)
			}
		}
	}
}
