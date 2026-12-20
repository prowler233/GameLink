package service

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"sort"
	"time"

	"gamelink/internal/matching"
	"gamelink/internal/model"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

//go:embed scripts/*.lua
var luaFiles embed.FS

func script(name string) *redis.Script {
	b, err := luaFiles.ReadFile("scripts/" + name + ".lua")
	if err != nil {
		panic(err)
	}
	return redis.NewScript(string(b))
}

var enqueueScript = script("enqueue")
var claimScript = script("claim")
var releaseScript = script("release")
var rankScript = script("rank")

func (s *Service) Enqueue(ctx context.Context, uid, game uint64, region string) (model.Ticket, error) {
	t := model.Ticket{}
	if !ValidRegion(region) {
		return t, Bad("请选择有效地区")
	}
	err := s.Tx(ctx, func(tx *gorm.DB) error {
		u, err := lockUser(tx, uid)
		if err != nil {
			return err
		}
		if u.CurrentRoomID != nil {
			return Conflict("请先离开当前房间")
		}
		if u.ActiveTicketID != nil {
			if err = tx.First(&t, "id = ?", *u.ActiveTicketID).Error; err != nil {
				return err
			}
			if t.Status == "queued" && t.GameID == game && t.Region == region {
				return nil
			}
			return Conflict("已有其他匹配，请先取消")
		}
		if _, err = enabledGame(tx, game); err != nil {
			return err
		}
		var stat model.GameStat
		err = tx.First(&stat, "game_id = ? AND user_id = ?", game, uid).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := time.Now().UTC()
		t = model.Ticket{ID: uuid.NewString(), UserID: uid, GameID: game, Region: region, Rating: max(0, 1000+stat.Wins*20-(stat.Played-stat.Wins)*10), Status: "queued", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if err = tx.Create(&t).Error; err != nil {
			return err
		}
		return tx.Model(&u).Update("active_ticket_id", t.ID).Error
	})
	if err == nil && t.Status == "queued" {
		if e := s.indexTicket(ctx, t); e != nil {
			s.Log.Warn("ticket durable; Redis index will retry", "ticket_id", t.ID, "error", e)
		}
	}
	return t, err
}

func (s *Service) indexTicket(ctx context.Context, t model.Ticket) error {
	return enqueueScript.Run(ctx, s.Redis, []string{poolKey(t.GameID, t.Region), leaseKey(t.ID)}, t.ID, t.CreatedAt.UnixMilli()).Err()
}

func (s *Service) CurrentTicket(ctx context.Context, uid uint64) (*model.Ticket, error) {
	var t model.Ticket
	err := s.DB.WithContext(ctx).Where("user_id = ?", uid).Order("created_at DESC,id DESC").First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &t, err
}

func (s *Service) CancelTicket(ctx context.Context, uid uint64, id string) error {
	return s.cancelTicket(ctx, uid, id, false)
}
func (s *Service) cancelTicket(ctx context.Context, uid uint64, id string, expired bool) error {
	var t model.Ticket
	err := s.Tx(ctx, func(tx *gorm.DB) error {
		u, err := lockUser(tx, uid)
		if err != nil {
			return err
		}
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, "id = ? AND user_id = ?", id, uid).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return NotFound()
			}
			return err
		}
		if t.Status == "canceled" || t.Status == "expired" {
			return nil
		}
		if t.Status != "queued" {
			return Conflict("匹配已成功，请进入房间")
		}
		status := "canceled"
		if expired {
			status = "expired"
		}
		if err = tx.Model(&t).Update("status", status).Error; err != nil {
			return err
		}
		if u.ActiveTicketID != nil && *u.ActiveTicketID == id {
			if err = tx.Model(&u).Update("active_ticket_id", nil).Error; err != nil {
				return err
			}
		}
		return emit(tx, "matchmaking.updated", []uint64{uid}, map[string]string{"ticket_id": id, "status": status})
	})
	if err == nil {
		if e := s.Redis.ZRem(ctx, poolKey(t.GameID, t.Region), id).Err(); e != nil {
			s.Log.Warn("canceled ticket index cleanup will retry", "error", e)
		}
	}
	return err
}

// MatchOnce repairs Redis from durable SQL tickets, proposes candidates, reserves
// them atomically in Lua, then commits assignments under SQL row locks.
func (s *Service) MatchOnce(ctx context.Context) error {
	var tickets []model.Ticket
	if err := s.DB.WithContext(ctx).Where("status = ?", "queued").Order("created_at,id").Limit(2000).Find(&tickets).Error; err != nil {
		return err
	}
	var games []model.Game
	if err := s.DB.WithContext(ctx).Find(&games).Error; err != nil {
		return err
	}
	gameMap := map[uint64]model.Game{}
	for _, g := range games {
		gameMap[g.ID] = g
	}
	pools := map[string][]model.Ticket{}
	now := time.Now().UTC()
	for _, t := range tickets {
		g, ok := gameMap[t.GameID]
		if !t.ExpiresAt.After(now) || !ok || !g.Enabled {
			if err := s.cancelTicket(ctx, t.UserID, t.ID, true); err != nil {
				var e *Error
				if !errors.As(err, &e) {
					return err
				}
			}
			continue
		}
		if err := s.indexTicket(ctx, t); err != nil {
			return err
		}
		key := poolKey(t.GameID, t.Region)
		pools[key] = append(pools[key], t)
	}
	for key, pool := range pools {
		for _, group := range matching.Propose(pool, gameMap[pool[0].GameID].MatchSize, now) {
			token := uuid.NewString()
			keys := []string{key}
			args := []any{token, 15000}
			leases := []string{}
			for _, t := range group {
				keys = append(keys, leaseKey(t.ID))
				leases = append(leases, leaseKey(t.ID))
				args = append(args, t.ID)
			}
			claimed, err := claimScript.Run(ctx, s.Redis, keys, args...).Int()
			if err != nil {
				return err
			}
			if claimed == 0 {
				continue
			}
			err = s.assign(ctx, group)
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			cleanupErr := releaseScript.Run(cleanupCtx, s.Redis, leases, token).Err()
			cancel()
			if cleanupErr != nil {
				s.Log.Warn("reservation release failed; TTL will recover", "error", cleanupErr)
			}
			if err != nil {
				var domain *Error
				if errors.As(err, &domain) {
					continue
				}
				return err
			}
		}
	}
	return nil
}

func (s *Service) assign(ctx context.Context, group []model.Ticket) error {
	sort.Slice(group, func(i, j int) bool { return group[i].UserID < group[j].UserID })
	return s.Tx(ctx, func(tx *gorm.DB) error {
		for _, t := range group {
			u, err := lockUser(tx, t.UserID)
			if err != nil {
				return err
			}
			if u.CurrentRoomID != nil || u.ActiveTicketID == nil || *u.ActiveTicketID != t.ID {
				return Conflict("候选玩家状态已改变")
			}
		}
		for _, t := range group {
			var fresh model.Ticket
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&fresh, "id = ?", t.ID).Error; err != nil {
				return err
			}
			if fresh.Status != "queued" || !fresh.ExpiresAt.After(time.Now().UTC()) {
				return Conflict("候选票据已失效")
			}
		}
		g, err := enabledGame(tx, group[0].GameID)
		if err != nil {
			return err
		}
		if g.MatchSize != len(group) {
			return Conflict("游戏匹配人数已改变")
		}
		now := time.Now().UTC()
		r := model.Room{ID: uuid.NewString(), GameID: g.ID, OwnerID: group[0].UserID, Name: fmt.Sprintf("%s · 默契小队", g.Name), Region: group[0].Region, Capacity: len(group), Status: "open", Source: "matchmaking", CreatedAt: now, UpdatedAt: now}
		if err = tx.Create(&r).Error; err != nil {
			return err
		}
		for _, t := range group {
			if err = tx.Create(&model.RoomMember{RoomID: r.ID, UserID: t.UserID, JoinedAt: now}).Error; err != nil {
				return err
			}
			if err = tx.Model(&model.User{}).Where("id = ?", t.UserID).Updates(map[string]any{"active_ticket_id": nil, "current_room_id": r.ID}).Error; err != nil {
				return err
			}
			if err = tx.Model(&model.Ticket{}).Where("id = ?", t.ID).Updates(map[string]any{"status": "matched", "room_id": r.ID}).Error; err != nil {
				return err
			}
			if err = emit(tx, "matchmaking.matched", []uint64{t.UserID}, map[string]string{"ticket_id": t.ID, "room_id": r.ID}); err != nil {
				return err
			}
		}
		return emitRoom(tx, r.ID)
	})
}
