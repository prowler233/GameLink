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

type CreateRoomInput struct {
	GameID   uint64 `json:"game_id"`
	Name     string `json:"name"`
	Region   string `json:"region"`
	Capacity int    `json:"capacity"`
}

func (s *Service) CreateRoom(ctx context.Context, uid uint64, in CreateRoomInput) (model.Room, error) {
	r := model.Room{ID: uuid.NewString(), GameID: in.GameID, OwnerID: uid, Name: strings.TrimSpace(in.Name), Region: in.Region, Capacity: in.Capacity, Status: "open", Source: "manual", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if n := utf8.RuneCountInString(r.Name); n < 2 || n > 80 || r.Capacity < 2 || r.Capacity > 10 || !ValidRegion(r.Region) {
		return r, Bad("房间名称需 2–80 字，人数需 2–10 人，且必须选择有效地区")
	}
	err := s.Tx(ctx, func(tx *gorm.DB) error {
		u, err := lockUser(tx, uid)
		if err != nil {
			return err
		}
		if u.CurrentRoomID != nil || u.ActiveTicketID != nil {
			return Conflict("请先离开当前房间或取消匹配")
		}
		if _, err = enabledGame(tx, in.GameID); err != nil {
			return err
		}
		if err = tx.Create(&r).Error; err != nil {
			return err
		}
		if err = tx.Create(&model.RoomMember{RoomID: r.ID, UserID: uid, JoinedAt: r.CreatedAt}).Error; err != nil {
			return err
		}
		if err = tx.Model(&u).Update("current_room_id", r.ID).Error; err != nil {
			return err
		}
		return emitRoom(tx, r.ID)
	})
	return r, err
}

func (s *Service) JoinRoom(ctx context.Context, uid uint64, id string) error {
	return s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, id)
		if err != nil {
			return err
		}
		if r.Status != "open" {
			return Conflict("房间已开始或已关闭")
		}
		if _, err = enabledGame(tx, r.GameID); err != nil {
			return err
		}
		u, err := lockUser(tx, uid)
		if err != nil {
			return err
		}
		if u.CurrentRoomID != nil && *u.CurrentRoomID == id {
			return nil
		}
		if u.CurrentRoomID != nil || u.ActiveTicketID != nil {
			return Conflict("请先离开当前房间或取消匹配")
		}
		var count int64
		if err = tx.Model(&model.RoomMember{}).Where("room_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(r.Capacity) {
			return Conflict("房间人数已满")
		}
		if err = tx.Create(&model.RoomMember{RoomID: id, UserID: uid, JoinedAt: time.Now().UTC()}).Error; err != nil {
			return err
		}
		if err = tx.Model(&u).Update("current_room_id", id).Error; err != nil {
			return err
		}
		return emitRoom(tx, id)
	})
}

func (s *Service) LeaveRoom(ctx context.Context, uid uint64, id string) error {
	return s.removeMember(ctx, uid, uid, id)
}

func (s *Service) KickMember(ctx context.Context, actor, target uint64, id string) error {
	if actor == target {
		return Bad("请使用离开房间操作")
	}
	return s.removeMember(ctx, actor, target, id)
}

func (s *Service) removeMember(ctx context.Context, actor, target uint64, id string) error {
	return s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, id)
		if err != nil {
			return err
		}
		if r.Status != "open" {
			return Conflict("仅等待中的房间可以退出或移除成员")
		}
		if actor != target && r.OwnerID != actor {
			return Forbidden()
		}
		u, err := lockUser(tx, target)
		if err != nil {
			return err
		}
		if u.CurrentRoomID == nil || *u.CurrentRoomID != id {
			return NotFound()
		}
		if err = tx.Where("room_id = ? AND user_id = ?", id, target).Delete(&model.RoomMember{}).Error; err != nil {
			return err
		}
		if err = tx.Model(&u).Update("current_room_id", nil).Error; err != nil {
			return err
		}
		var members []model.RoomMember
		if err = tx.Where("room_id = ?", id).Order("joined_at,user_id").Find(&members).Error; err != nil {
			return err
		}
		if len(members) == 0 {
			err = tx.Model(&r).Update("status", "closed").Error
		} else if r.OwnerID == target {
			err = tx.Model(&r).Update("owner_id", members[0].UserID).Error
		}
		if err != nil {
			return err
		}
		return emitRoom(tx, id, target)
	})
}

func (s *Service) Ready(ctx context.Context, uid uint64, id string, ready bool) error {
	return s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, id)
		if err != nil {
			return err
		}
		if r.Status != "open" {
			return Conflict("房间已锁定")
		}
		var member model.RoomMember
		if err = tx.First(&member, "room_id = ? AND user_id = ?", id, uid).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return Forbidden()
			}
			return err
		}
		if err = tx.Model(&member).Update("ready", ready).Error; err != nil {
			return err
		}
		return emitRoom(tx, id)
	})
}

func (s *Service) StartRoom(ctx context.Context, uid uint64, id string) error {
	return s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, id)
		if err != nil {
			return err
		}
		if r.OwnerID != uid {
			return Forbidden()
		}
		if r.Status != "open" {
			return Conflict("房间已开始或已关闭")
		}
		if _, err = enabledGame(tx, r.GameID); err != nil {
			return err
		}
		var members []model.RoomMember
		if err = tx.Where("room_id = ?", id).Find(&members).Error; err != nil {
			return err
		}
		if len(members) < 2 {
			return Conflict("至少需要两位玩家")
		}
		for _, m := range members {
			if !m.Ready {
				return Conflict("请等待所有成员准备")
			}
		}
		if err = tx.Model(&r).Update("status", "in_progress").Error; err != nil {
			return err
		}
		return emitRoom(tx, id)
	})
}

func (s *Service) CloseRoom(ctx context.Context, uid uint64, id string) error {
	return s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, id)
		if err != nil {
			return err
		}
		if r.OwnerID != uid {
			return Forbidden()
		}
		if r.Status != "open" {
			return Conflict("仅等待中的房间可以关闭")
		}
		ids, err := roomTargets(tx, id)
		if err != nil {
			return err
		}
		for _, userID := range ids {
			u, e := lockUser(tx, userID)
			if e != nil {
				return e
			}
			if u.CurrentRoomID != nil && *u.CurrentRoomID == id {
				if e = tx.Model(&u).Update("current_room_id", nil).Error; e != nil {
					return e
				}
			}
		}
		if err = tx.Model(&r).Update("status", "closed").Error; err != nil {
			return err
		}
		return emitRoom(tx, id)
	})
}

func (s *Service) Room(ctx context.Context, id string) (model.RoomView, error) {
	var view model.RoomView
	// A single repeatable-read transaction yields a coherent room/member snapshot.
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&view.Room, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound()
			}
			return err
		}
		if err := tx.First(&view.Game, view.GameID).Error; err != nil {
			return err
		}
		view.Members = []model.RoomMember{}
		return tx.Table("room_members").Select("room_members.*, users.username").Joins("JOIN users ON users.id = room_members.user_id").Where("room_id = ?", id).Order("joined_at,user_id").Scan(&view.Members).Error
	})
	if err != nil {
		return view, err
	}
	ids := make([]uint64, 0, len(view.Members))
	for _, m := range view.Members {
		ids = append(ids, m.UserID)
	}
	online, _ := s.Presence(ctx, ids)
	for i := range view.Members {
		view.Members[i].Online = online[view.Members[i].UserID]
	}
	return view, nil
}

func (s *Service) Rooms(ctx context.Context, game uint64, region string, page int) ([]model.RoomView, int64, error) {
	q := s.DB.WithContext(ctx).Model(&model.Room{}).Where("status = ?", "open")
	if game > 0 {
		q = q.Where("game_id = ?", game)
	}
	if region != "" {
		q = q.Where("region = ?", region)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []model.Room
	if err := q.Order("created_at DESC,id").Limit(24).Offset((page - 1) * 24).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	views := make([]model.RoomView, 0, len(rows))
	for _, r := range rows {
		v, err := s.Room(ctx, r.ID)
		if err != nil {
			return nil, 0, err
		}
		views = append(views, v)
	}
	return views, total, nil
}
