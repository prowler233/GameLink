// Package matching implements GameLink's small, deterministic Match Function.
// Ticket -> pool -> proposal -> assignment follows Open Match's public concepts.
package matching

import (
	"math"
	"sort"
	"time"

	"gamelink/internal/model"
)

func Tolerance(created, now time.Time) int {
	wait := int(now.Sub(created).Seconds())
	if wait < 0 {
		wait = 0
	}
	return 100 + min(wait/10*50, 900)
}

// Propose prioritizes older tickets and then the closest rating. Every pair
// must satisfy both players' widening windows; a fresh ticket cannot be dragged
// into an arbitrarily uneven group by an old ticket.
func Propose(tickets []model.Ticket, size int, now time.Time) [][]model.Ticket {
	if size < 2 || size > 10 {
		return nil
	}
	pool := append([]model.Ticket(nil), tickets...)
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].CreatedAt.Equal(pool[j].CreatedAt) {
			return pool[i].ID < pool[j].ID
		}
		return pool[i].CreatedAt.Before(pool[j].CreatedAt)
	})
	used := map[string]bool{}
	result := [][]model.Ticket{}
	for _, anchor := range pool {
		if used[anchor.ID] || !anchor.ExpiresAt.After(now) {
			continue
		}
		candidates := append([]model.Ticket(nil), pool...)
		sort.SliceStable(candidates, func(i, j int) bool {
			return math.Abs(float64(candidates[i].Rating-anchor.Rating)) < math.Abs(float64(candidates[j].Rating-anchor.Rating))
		})
		group := []model.Ticket{anchor}
		for _, t := range candidates {
			if len(group) == size {
				break
			}
			if used[t.ID] || t.ID == anchor.ID || !t.ExpiresAt.After(now) || t.GameID != anchor.GameID || t.Region != anchor.Region {
				continue
			}
			compatible := true
			for _, m := range group {
				if abs(t.Rating-m.Rating) > min(Tolerance(t.CreatedAt, now), Tolerance(m.CreatedAt, now)) {
					compatible = false
					break
				}
			}
			if compatible {
				group = append(group, t)
			}
		}
		if len(group) == size {
			result = append(result, group)
			for _, t := range group {
				used[t.ID] = true
			}
		}
	}
	return result
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
