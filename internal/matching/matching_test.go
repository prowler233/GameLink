package matching

import (
	"fmt"
	"testing"
	"time"

	"gamelink/internal/model"
)

func TestProposalInvariants(t *testing.T) {
	now := time.Now().UTC()
	tickets := []model.Ticket{}
	for i := 0; i < 50; i++ {
		tickets = append(tickets, model.Ticket{ID: fmt.Sprintf("%03d", i), GameID: 1, Region: "asia", Rating: 1000 + (i%5)*30, CreatedAt: now.Add(-time.Duration(50-i) * time.Second), ExpiresAt: now.Add(time.Minute)})
	}
	groups := Propose(tickets, 5, now)
	if len(groups) != 10 {
		t.Fatalf("wanted 10 groups, got %d", len(groups))
	}
	seen := map[string]bool{}
	for _, group := range groups {
		if len(group) != 5 {
			t.Fatal("partial match")
		}
		for _, a := range group {
			if seen[a.ID] {
				t.Fatal("duplicate assignment")
			}
			seen[a.ID] = true
			for _, b := range group {
				if abs(a.Rating-b.Rating) > min(Tolerance(a.CreatedAt, now), Tolerance(b.CreatedAt, now)) {
					t.Fatal("uneven match")
				}
			}
		}
	}
	if groups[0][0].ID != "000" {
		t.Fatal("oldest compatible ticket lost priority")
	}
}
func TestWindowsAndPoolIsolation(t *testing.T) {
	now := time.Now().UTC()
	a := model.Ticket{ID: "a", GameID: 1, Region: "asia", Rating: 1000, CreatedAt: now.Add(-3 * time.Minute), ExpiresAt: now.Add(time.Minute)}
	b := a
	b.ID = "b"
	b.Rating = 1500
	b.CreatedAt = now
	if len(Propose([]model.Ticket{a, b}, 2, now)) != 0 {
		t.Fatal("old ticket overrode fresh player's tolerance")
	}
	b.CreatedAt = now.Add(-3 * time.Minute)
	if len(Propose([]model.Ticket{a, b}, 2, now)) != 1 {
		t.Fatal("widening did not work")
	}
	b.Region = "europe"
	if len(Propose([]model.Ticket{a, b}, 2, now)) != 0 {
		t.Fatal("cross-region match")
	}
	b.Region = "asia"
	b.GameID = 2
	if len(Propose([]model.Ticket{a, b}, 2, now)) != 0 {
		t.Fatal("cross-game match")
	}
	b.GameID = 1
	b.ExpiresAt = now
	if len(Propose([]model.Ticket{a, b}, 2, now)) != 0 {
		t.Fatal("expired ticket matched")
	}
	if Tolerance(now.Add(time.Hour), now) != 100 || Tolerance(now.Add(-time.Hour), now) != 1000 {
		t.Fatal("window bounds")
	}
	if len(Propose([]model.Ticket{a, b}, 1, now)) != 0 {
		t.Fatal("invalid size accepted")
	}
}
