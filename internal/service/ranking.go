package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gamelink/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func rankKey(game uint64) string   { return fmt.Sprintf("gl:rank:%d", game) }
func rankMember(uid uint64) string { return fmt.Sprintf("%020d", uid) }

func (s *Service) projectStats(ctx context.Context, stats []model.GameStat) error {
	for _, stat := range stats {
		if err := rankScript.Run(ctx, s.Redis, []string{rankKey(stat.GameID), rankKey(stat.GameID) + ":versions"}, rankMember(stat.UserID), stat.Score, stat.Played).Err(); err != nil {
			return err
		}
	}
	return nil
}

// Results are accepted only through the admin route. The room lock and unique
// score_entries key prevent repeated or concurrent submissions from adding score.
func (s *Service) CompleteRoom(ctx context.Context, id string, winnerIDs []uint64) error {
	winners := map[uint64]bool{}
	for _, uid := range winnerIDs {
		if winners[uid] {
			return Bad("获胜玩家不能重复")
		}
		winners[uid] = true
	}
	if len(winners) == 0 {
		return Bad("请至少选择一位获胜玩家")
	}
	return s.Tx(ctx, func(tx *gorm.DB) error {
		r, err := lockRoom(tx, id)
		if err != nil {
			return err
		}
		if r.Status != "in_progress" {
			return Conflict("房间未开始或已结算")
		}
		ids, err := roomTargets(tx, id)
		if err != nil {
			return err
		}
		members := map[uint64]bool{}
		for _, uid := range ids {
			members[uid] = true
		}
		for uid := range winners {
			if !members[uid] {
				return Bad("获胜玩家必须属于该房间")
			}
		}
		stats := []model.GameStat{}
		for _, uid := range ids {
			u, e := lockUser(tx, uid)
			if e != nil {
				return e
			}
			points := 5
			win := 0
			if winners[uid] {
				points = 25
				win = 1
			}
			entry := model.ScoreEntry{RoomID: id, UserID: uid, GameID: r.GameID, Points: points, Won: winners[uid], CreatedAt: time.Now().UTC()}
			if e = tx.Create(&entry).Error; e != nil {
				return e
			}
			stat := model.GameStat{GameID: r.GameID, UserID: uid, Score: points, Wins: win, Played: 1}
			if e = tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "game_id"}, {Name: "user_id"}}, DoUpdates: clause.Assignments(map[string]any{"score": gorm.Expr("score + ?", points), "wins": gorm.Expr("wins + ?", win), "played": gorm.Expr("played + 1")})}).Create(&stat).Error; e != nil {
				return e
			}
			if e = tx.First(&stat, "game_id = ? AND user_id = ?", r.GameID, uid).Error; e != nil {
				return e
			}
			stats = append(stats, stat)
			if u.CurrentRoomID != nil && *u.CurrentRoomID == id {
				if e = tx.Model(&u).Update("current_room_id", nil).Error; e != nil {
					return e
				}
			}
		}
		if err = tx.Model(&r).Update("status", "completed").Error; err != nil {
			return err
		}
		if err = emit(tx, "scores.updated", ids, stats); err != nil {
			return err
		}
		return emitRoom(tx, id)
	})
}

func (s *Service) Leaderboard(ctx context.Context, game uint64) ([]model.GameStat, string, error) {
	// Rebuild once after cache loss. Normal reads touch only the top 100 IDs;
	// outbox events maintain scores thereafter. Redis uses noeviction in Compose.
	ready, cacheErr := s.Redis.Exists(ctx, rankKey(game)+":ready").Result()
	if cacheErr == nil && ready == 0 {
		var all []model.GameStat
		if err := s.DB.WithContext(ctx).Where("game_id = ?", game).Find(&all).Error; err != nil {
			return nil, "", err
		}
		cacheErr = s.projectStats(ctx, all)
		if cacheErr == nil {
			cacheErr = s.Redis.Set(ctx, rankKey(game)+":ready", "1", 0).Err()
		}
	}
	if cacheErr == nil {
		entries, e := s.Redis.ZRevRangeWithScores(ctx, rankKey(game), 0, 99).Result()
		if e == nil {
			ids := []uint64{}
			for _, entry := range entries {
				id, parseErr := strconv.ParseUint(entry.Member.(string), 10, 64)
				if parseErr != nil {
					return nil, "", parseErr
				}
				ids = append(ids, id)
			}
			stats := []model.GameStat{}
			if len(ids) == 0 {
				return stats, "redis", nil
			}
			if e = s.DB.WithContext(ctx).Table("game_stats").Select("game_stats.*,users.username").Joins("JOIN users ON users.id=game_stats.user_id").Where("game_id = ? AND user_id IN ?", game, ids).Scan(&stats).Error; e != nil {
				return nil, "", e
			}
			byID := map[uint64]model.GameStat{}
			for _, stat := range stats {
				byID[stat.UserID] = stat
			}
			result := []model.GameStat{}
			for i, id := range ids {
				if stat, ok := byID[id]; ok {
					stat.Rank = i + 1
					stat.Score = int(entries[i].Score)
					result = append(result, stat)
				}
			}
			return result, "redis", nil
		}
	}
	rows := []model.GameStat{}
	err := s.DB.WithContext(ctx).Table("game_stats").Select("game_stats.*,users.username").Joins("JOIN users ON users.id=game_stats.user_id").Where("game_id = ?", game).Order("score DESC,user_id DESC").Limit(100).Scan(&rows).Error
	for i := range rows {
		rows[i].Rank = i + 1
	}
	return rows, "mysql", err
}
