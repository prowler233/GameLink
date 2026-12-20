package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gamelink/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s *Service) SendMessage(ctx context.Context, uid uint64, roomID, clientID, content string) (model.Message, error) {
	content = strings.TrimSpace(content)
	msg := model.Message{RoomID: roomID, UserID: uid, ClientID: clientID, Content: content, CreatedAt: time.Now().UTC()}
	if _, err := uuid.Parse(clientID); err != nil {
		return msg, Bad("client_id 必须是 UUID")
	}
	if n := utf8.RuneCountInString(content); n < 1 || n > 1000 {
		return msg, Bad("消息需要 1–1000 字")
	}
	err := s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, roomID)
		if err != nil {
			return err
		}
		var member model.RoomMember
		if err = tx.First(&member, "room_id = ? AND user_id = ?", roomID, uid).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return Forbidden()
			}
			return err
		}
		var existing model.Message
		err = tx.Where("room_id = ? AND user_id = ? AND client_id = ?", roomID, uid, clientID).First(&existing).Error
		if err == nil {
			if existing.Content != content {
				return Conflict("同一个 client_id 不能用于不同消息")
			}
			msg = existing
			return tx.Model(&model.User{}).Where("id = ?", uid).Pluck("username", &msg.Username).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if r.Status != "open" && r.Status != "in_progress" {
			return Conflict("房间聊天已结束")
		}
		if err = tx.Create(&msg).Error; err != nil {
			return err
		}
		var user model.User
		if err = tx.First(&user, uid).Error; err != nil {
			return err
		}
		msg.Username = user.Username
		ids, err := roomTargets(tx, roomID)
		if err != nil {
			return err
		}
		return emit(tx, "message.created", ids, msg)
	})
	return msg, err
}

func (s *Service) Messages(ctx context.Context, uid uint64, roomID string, after uint64, limit int) ([]model.Message, error) {
	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.RoomMember{}).Where("room_id = ? AND user_id = ?", roomID, uid).Count(&count).Error; err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, Forbidden()
	}
	rows := []model.Message{}
	q := s.DB.WithContext(ctx).Table("messages").Select("messages.*,users.username").Joins("JOIN users ON users.id = messages.user_id").Where("room_id = ?", roomID)
	if after > 0 {
		q = q.Where("messages.id > ?", after).Order("messages.id ASC")
	} else {
		q = q.Order("messages.id DESC")
	}
	if err := q.Limit(limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if after == 0 {
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	return rows, nil
}
