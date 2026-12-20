package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gamelink/internal/auth"
	"gamelink/internal/config"
	"gamelink/internal/model"
	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string      { return e.Message }
func Bad(message string) error      { return &Error{400, "invalid_request", message} }
func Conflict(message string) error { return &Error{409, "conflict", message} }
func Forbidden() error              { return &Error{403, "forbidden", "没有此操作的权限"} }
func NotFound() error               { return &Error{404, "not_found", "资源不存在"} }
func Unauthorized() error           { return &Error{401, "unauthorized", "请重新登录"} }
func Unavailable() error {
	return &Error{503, "unavailable", "服务暂时不可用，请稍后重试"}
}

type Service struct {
	DB        *gorm.DB
	Redis     *redis.Client
	Tokens    auth.Tokens
	Config    config.Config
	Log       *slog.Logger
	dummyHash []byte
}

func (s *Service) Tx(ctx context.Context, fn func(*gorm.DB) error) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := s.DB.WithContext(ctx).Transaction(fn)
		var m *mysql.MySQLError
		if errors.As(err, &m) && (m.Number == 1213 || m.Number == 1205) && attempt < 2 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 20 * time.Millisecond):
				continue
			}
		}
		return err
	}
	return errors.New("transaction retry exhausted")
}

func lockUser(tx *gorm.DB, id uint64) (model.User, error) {
	var u model.User
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return u, NotFound()
	}
	return u, err
}

func lockRoom(tx *gorm.DB, id string) (model.Room, error) {
	var room model.Room
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&room, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return room, NotFound()
	}
	return room, err
}

func enabledGame(tx *gorm.DB, id uint64) (model.Game, error) {
	var g model.Game
	err := tx.First(&g, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return g, NotFound()
	}
	if err == nil && !g.Enabled {
		return g, Conflict("该游戏已暂停组队")
	}
	return g, err
}

type Event struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Data       json.RawMessage `json:"data"`
	OccurredAt time.Time       `json:"occurred_at"`
}

type Dispatch struct {
	Targets []uint64 `json:"targets"`
	Event   Event    `json:"event"`
}

func emit(tx *gorm.DB, kind string, targets []uint64, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	users, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	return tx.Create(&model.Outbox{EventID: uuid.NewString(), Type: kind, Targets: string(users), Payload: string(data), CreatedAt: time.Now().UTC()}).Error
}

func roomTargets(tx *gorm.DB, roomID string) ([]uint64, error) {
	var ids []uint64
	err := tx.Model(&model.RoomMember{}).Where("room_id = ?", roomID).Order("user_id").Pluck("user_id", &ids).Error
	return ids, err
}

func emitRoom(tx *gorm.DB, roomID string, extra ...uint64) error {
	ids, err := roomTargets(tx, roomID)
	if err != nil {
		return err
	}
	ids = append(ids, extra...)
	return emit(tx, "room.updated", ids, map[string]string{"room_id": roomID})
}

func poolKey(game uint64, region string) string { return fmt.Sprintf("gl:queue:%d:%s", game, region) }
func leaseKey(ticket string) string             { return "gl:lease:" + ticket }
func ValidRegion(region string) bool {
	return region == "asia" || region == "europe" || region == "america"
}
