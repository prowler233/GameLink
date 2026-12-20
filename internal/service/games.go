package service

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"gamelink/internal/model"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9-]{2,40}$`)

func (s *Service) Games(ctx context.Context, includeDisabled bool) ([]model.Game, error) {
	games := []model.Game{}
	q := s.DB.WithContext(ctx).Order("id")
	if !includeDisabled {
		q = q.Where("enabled = ?", true)
	}
	err := q.Find(&games).Error
	return games, err
}

func ValidateGame(g model.Game) error {
	if !slugPattern.MatchString(g.Slug) || utf8.RuneCountInString(strings.TrimSpace(g.Name)) < 2 || utf8.RuneCountInString(g.Name) > 80 || utf8.RuneCountInString(g.Genre) < 1 || utf8.RuneCountInString(g.Genre) > 40 || utf8.RuneCountInString(g.Description) > 500 || g.MatchSize < 2 || g.MatchSize > 10 {
		return Bad("游戏字段无效；队伍人数必须在 2–10 之间")
	}
	return nil
}

func (s *Service) SaveGame(ctx context.Context, g model.Game) (model.Game, error) {
	if err := ValidateGame(g); err != nil {
		return g, err
	}
	var err error
	if g.ID == 0 {
		err = s.DB.WithContext(ctx).Create(&g).Error
	} else {
		result := s.DB.WithContext(ctx).Model(&model.Game{}).Where("id = ?", g.ID).Select("slug", "name", "genre", "description", "match_size", "enabled").Updates(&g)
		err = result.Error
		if err == nil {
			var count int64
			err = s.DB.WithContext(ctx).Model(&model.Game{}).Where("id = ?", g.ID).Count(&count).Error
			if err == nil && count == 0 {
				err = NotFound()
			}
		}
	}
	return g, err
}
