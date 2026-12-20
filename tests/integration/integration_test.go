package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gamelink/internal/config"
	"gamelink/internal/httpapi"
	"gamelink/internal/model"
	"gamelink/internal/realtime"
	"gamelink/internal/service"
	"gamelink/migrations"
	driver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type suite struct {
	s    *service.Service
	ctx  context.Context
	game model.Game
	hash string
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func domainStatus(err error) int {
	var e *service.Error
	if errors.As(err, &e) {
		return e.Status
	}
	if err == nil {
		return 0
	}
	return 500
}
func (f *suite) reset(t *testing.T) {
	for _, table := range []string{"outbox", "score_entries", "game_stats", "messages", "tickets", "room_members", "rooms", "users", "games"} {
		must(t, f.s.DB.Exec("DELETE FROM "+table).Error)
	}
	must(t, f.s.Redis.FlushDB(f.ctx).Err())
	f.game = model.Game{Slug: "integration-duel", Name: "测试竞技", Genre: "竞技", Description: "真实 MySQL 和 Redis 集成测试", MatchSize: 2, Enabled: true}
	must(t, f.s.DB.Create(&f.game).Error)
}
func (f *suite) users(t *testing.T, n int) []model.User {
	users := make([]model.User, n)
	for i := range users {
		users[i] = model.User{Username: fmt.Sprintf("player_%03d", i), Email: fmt.Sprintf("player%d@test.local", i), PasswordHash: f.hash, Role: "user", CreatedAt: time.Now().UTC()}
	}
	must(t, f.s.DB.Create(&users).Error)
	return users
}
func (f *suite) room(t *testing.T, users []model.User, capacity int) model.Room {
	r, err := f.s.CreateRoom(f.ctx, users[0].ID, service.CreateRoomInput{GameID: f.game.ID, Name: "集成测试房间", Region: "asia", Capacity: capacity})
	must(t, err)
	for _, u := range users[1:] {
		must(t, f.s.JoinRoom(f.ctx, u.ID, r.ID))
	}
	return r
}
func (f *suite) token(t *testing.T, uid uint64) string {
	raw, err := f.s.Tokens.Issue(uid)
	must(t, err)
	return raw
}
func req(t *testing.T, handler http.Handler, method, path, token, origin string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		must(t, err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}
func status(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
	}
}

func TestIntegration(t *testing.T) {
	if os.Getenv("INTEGRATION") != "1" {
		t.Skip("set INTEGRATION=1 and explicit isolated MySQL/Redis test addresses")
	}
	dsn, err := driver.ParseDSN(os.Getenv("MYSQL_TEST_DSN"))
	must(t, err)
	if !strings.HasPrefix(dsn.DBName, "gamelink_test") || os.Getenv("REDIS_TEST_ADDR") == "" {
		t.Fatal("refusing destructive setup outside an explicit gamelink_test database")
	}
	dsn.ParseTime = true
	dsn.Loc = time.UTC
	dsn.Timeout = 3 * time.Second
	db, err := gorm.Open(mysql.Open(dsn.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(t, err)
	sqlDB, err := db.DB()
	must(t, err)
	sqlDB.SetMaxOpenConns(40)
	defer sqlDB.Close()
	r := redis.NewClient(&redis.Options{Addr: os.Getenv("REDIS_TEST_ADDR"), DB: 15})
	defer r.Close()
	ctx := context.Background()
	must(t, r.Ping(ctx).Err())
	must(t, migrations.Apply(ctx, sqlDB))
	must(t, migrations.Apply(ctx, sqlDB))
	c := config.Config{JWTSecret: "integration-secret-more-than-thirty-two-bytes", Origin: "http://gamelink.test", TokenTTL: time.Hour}
	s := service.New(db, r, c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hash, err := bcrypt.GenerateFromPassword([]byte("integration-password"), bcrypt.DefaultCost)
	must(t, err)
	f := &suite{s: s, ctx: ctx, hash: string(hash)}

	t.Run("auth_http_permissions_csrf_and_revocation", func(t *testing.T) {
		f.reset(t)
		h := httpapi.New(s, realtime.New(s))
		body := map[string]any{"username": "new_player", "email": "new@test.local", "password": "a-long-enough-password"}
		registered := req(t, h, "POST", "/api/v1/auth/register", "", c.Origin, body)
		status(t, registered, 201)
		var session struct {
			User  model.User `json:"user"`
			Token string     `json:"access_token"`
		}
		must(t, json.Unmarshal(registered.Body.Bytes(), &session))
		if session.User.Role != "user" || len(registered.Result().Cookies()) != 1 || !registered.Result().Cookies()[0].HttpOnly {
			t.Fatal("unsafe registration/session")
		}
		status(t, req(t, h, "POST", "/api/v1/auth/register", "", c.Origin, body), 409)
		status(t, req(t, h, "POST", "/api/v1/auth/login", "", c.Origin, map[string]string{"email": "new@test.local", "password": "wrong"}), 401)
		status(t, req(t, h, "POST", "/api/v1/auth/login", "", c.Origin, map[string]string{"email": "new@test.local", "password": "a-long-enough-password"}), 200)
		status(t, req(t, h, "GET", "/api/v1/auth/me", session.Token, "", nil), 200)
		status(t, req(t, h, "POST", "/api/v1/rooms", "", "", nil), 401)
		status(t, req(t, h, "POST", "/api/v1/admin/games", session.Token, "", map[string]any{}), 403)
		status(t, req(t, h, "POST", "/api/v1/rooms", session.Token, "http://evil.test", map[string]any{}), 403)
		cookieReq := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
		cookieReq.AddCookie(registered.Result().Cookies()[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, cookieReq)
		status(t, w, 403)
		status(t, req(t, h, "POST", "/api/v1/rooms", session.Token, c.Origin, map[string]any{"unknown": true}), 400)
		status(t, req(t, h, "PUT", "/api/v1/rooms/bogus/ready", session.Token, c.Origin, map[string]any{}), 400)
		status(t, req(t, h, "GET", "/api/v1/rooms?page=-1", "", "", nil), 400)
		status(t, req(t, h, "POST", "/api/v1/auth/logout", session.Token, c.Origin, nil), 204)
		status(t, req(t, h, "GET", "/api/v1/auth/me", session.Token, "", nil), 401)
	})
	t.Run("room_capacity_32_concurrent_joins_and_owner_transfer", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 33)
		room := f.room(t, users[:1], 5)
		var joined atomic.Int32
		var wg sync.WaitGroup
		failures := make(chan error, 32)
		for _, u := range users[1:] {
			wg.Add(1)
			go func(uid uint64) {
				defer wg.Done()
				err := s.JoinRoom(ctx, uid, room.ID)
				if err == nil {
					joined.Add(1)
				} else if domainStatus(err) != 409 {
					failures <- err
				}
			}(u.ID)
		}
		wg.Wait()
		close(failures)
		for err := range failures {
			must(t, err)
		}
		if joined.Load() != 4 {
			t.Fatalf("joined %d", joined.Load())
		}
		view, err := s.Room(ctx, room.ID)
		must(t, err)
		if len(view.Members) != 5 {
			t.Fatal("overfilled room")
		}
		must(t, s.JoinRoom(ctx, users[0].ID, room.ID))
		_, err = s.Enqueue(ctx, users[0].ID, f.game.ID, "asia")
		if domainStatus(err) != 409 {
			t.Fatal("room and ticket overlapped")
		}
		must(t, s.LeaveRoom(ctx, users[0].ID, room.ID))
		view, err = s.Room(ctx, room.ID)
		must(t, err)
		if view.OwnerID == users[0].ID || len(view.Members) != 4 {
			t.Fatal("owner transfer failed")
		}
		must(t, s.CloseRoom(ctx, view.OwnerID, room.ID))
		var occupied int64
		must(t, db.Model(&model.User{}).Where("current_room_id IS NOT NULL").Count(&occupied).Error)
		if occupied != 0 {
			t.Fatal("close leaked membership")
		}
	})
	t.Run("ready_start_and_exactly_once_result_transaction", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 3)
		room := f.room(t, users, 3)
		if domainStatus(s.StartRoom(ctx, users[0].ID, room.ID)) != 409 {
			t.Fatal("started with unready members")
		}
		if domainStatus(s.StartRoom(ctx, users[1].ID, room.ID)) != 403 {
			t.Fatal("non-owner started room")
		}
		for _, u := range users {
			must(t, s.Ready(ctx, u.ID, room.ID, true))
		}
		must(t, s.StartRoom(ctx, users[0].ID, room.ID))
		if domainStatus(s.LeaveRoom(ctx, users[1].ID, room.ID)) != 409 {
			t.Fatal("left in-progress match")
		}
		if domainStatus(s.CompleteRoom(ctx, room.ID, []uint64{999999})) != 400 {
			t.Fatal("foreign winner accepted")
		}
		var completed atomic.Int32
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := s.CompleteRoom(ctx, room.ID, []uint64{users[0].ID})
				if err == nil {
					completed.Add(1)
				} else if domainStatus(err) != 409 {
					errs <- err
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			must(t, err)
		}
		if completed.Load() != 1 {
			t.Fatal("duplicate settlement")
		}
		var entries []model.ScoreEntry
		must(t, db.Where("room_id = ?", room.ID).Find(&entries).Error)
		if len(entries) != 3 {
			t.Fatal("missing scores")
		}
		rows, source, err := s.Leaderboard(ctx, f.game.ID)
		must(t, err)
		if source != "redis" || len(rows) != 3 || rows[0].UserID != users[0].ID || rows[0].Score != 25 || rows[1].Score != 5 || rows[1].Played != 1 {
			t.Fatalf("bad leaderboard %+v %s", rows, source)
		}
		if rows[1].UserID < rows[2].UserID {
			t.Fatal("unstable tie order")
		}
		must(t, r.FlushDB(ctx).Err())
		rows, _, err = s.Leaderboard(ctx, f.game.ID)
		must(t, err)
		if len(rows) != 3 {
			t.Fatal("Redis reconstruction failed")
		}
		bad := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 20 * time.Millisecond, MaxRetries: -1})
		defer bad.Close()
		fallback := *s
		fallback.Redis = bad
		rows, source, err = fallback.Leaderboard(ctx, f.game.ID)
		must(t, err)
		if source != "mysql" || len(rows) != 3 {
			t.Fatal("SQL fallback failed")
		}
		for _, u := range users {
			var fresh model.User
			must(t, db.First(&fresh, u.ID).Error)
			if fresh.CurrentRoomID != nil {
				t.Fatal("settlement leaked room pointer")
			}
		}
	})
	t.Run("chat_idempotency_history_pagination_and_database_rollback", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 3)
		room := f.room(t, users[:2], 2)
		id := uuid.NewString()
		first, err := s.SendMessage(ctx, users[0].ID, room.ID, id, "hello 队友")
		must(t, err)
		again, err := s.SendMessage(ctx, users[0].ID, room.ID, id, "hello 队友")
		must(t, err)
		if first.ID != again.ID || again.Username == "" {
			t.Fatal("retry inserted duplicate or lost sender")
		}
		_, err = s.SendMessage(ctx, users[0].ID, room.ID, id, "different")
		if domainStatus(err) != 409 {
			t.Fatal("conflicting retry accepted")
		}
		_, err = s.SendMessage(ctx, users[2].ID, room.ID, uuid.NewString(), "intruder")
		if domainStatus(err) != 403 {
			t.Fatal("outsider can chat")
		}
		for i := 0; i < 20; i++ {
			_, err = s.SendMessage(ctx, users[1].ID, room.ID, uuid.NewString(), fmt.Sprintf("message-%02d", i))
			must(t, err)
		}
		var cursor uint64
		seen := map[uint64]bool{}
		for {
			page, err := s.Messages(ctx, users[0].ID, room.ID, cursor, 7)
			must(t, err)
			if len(page) == 0 {
				break
			}
			for _, msg := range page {
				if seen[msg.ID] || msg.ID <= cursor {
					t.Fatal("history duplicated or unordered")
				}
				seen[msg.ID] = true
				cursor = msg.ID
			}
		}
		// Initial history returns newest N in ascending order. A reconnect cursor
		// pages strictly after its last acknowledged/history message.
		if len(seen) != 7 {
			t.Fatalf("initial newest page has %d", len(seen))
		}
		all, err := s.Messages(ctx, users[0].ID, room.ID, first.ID, 100)
		must(t, err)
		if len(all) != 20 {
			t.Fatal("cursor lost messages")
		}
		var previous model.Outbox
		must(t, db.First(&previous).Error)
		// Force a real SQL unique-key failure in the outbox INSERT, without
		// requiring privileged MySQL triggers. The message INSERT must roll back.
		must(t, db.Callback().Create().Before("gorm:create").Register("integration:duplicate_outbox", func(tx *gorm.DB) {
			if tx.Statement.Table == "outbox" {
				tx.Statement.SetColumn("EventID", previous.EventID)
			}
		}))
		t.Cleanup(func() { _ = db.Callback().Create().Remove("integration:duplicate_outbox") })
		failedID := uuid.NewString()
		_, err = s.SendMessage(ctx, users[0].ID, room.ID, failedID, "must rollback")
		if err == nil {
			t.Fatal("injected failure ignored")
		}
		var count int64
		must(t, db.Model(&model.Message{}).Where("client_id = ?", failedID).Count(&count).Error)
		if count != 0 {
			t.Fatal("message committed without outbox")
		}
		_, err = s.CreateRoom(ctx, users[2].ID, service.CreateRoomInput{GameID: f.game.ID, Name: "must rollback", Region: "asia", Capacity: 2})
		if err == nil {
			t.Fatal("outbox failure did not roll back room")
		}
		var outsider model.User
		must(t, db.First(&outsider, users[2].ID).Error)
		if outsider.CurrentRoomID != nil {
			t.Fatal("room rollback leaked user pointer")
		}
	})
	t.Run("lua_atomic_claim_and_owner_checked_release", func(t *testing.T) {
		f.reset(t)
		body, err := os.ReadFile("../../internal/service/scripts/claim.lua")
		must(t, err)
		claim := redis.NewScript(string(body))
		releaseBody, err := os.ReadFile("../../internal/service/scripts/release.lua")
		must(t, err)
		release := redis.NewScript(string(releaseBody))
		must(t, r.ZAdd(ctx, "test:pool", redis.Z{Score: 1, Member: "a"}, redis.Z{Score: 2, Member: "b"}).Err())
		var successes atomic.Int32
		var wg sync.WaitGroup
		errs := make(chan error, 32)
		for i := 0; i < 32; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				n, e := claim.Run(ctx, r, []string{"test:pool", "test:lease:a", "test:lease:b"}, uuid.NewString(), 15000, "a", "b").Int()
				if e != nil {
					errs <- e
				} else if n == 1 {
					successes.Add(1)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			must(t, err)
		}
		if successes.Load() != 1 {
			t.Fatal("claim is not atomic")
		}
		must(t, release.Run(ctx, r, []string{"test:lease:a", "test:lease:b"}, "wrong-owner").Err())
		if r.Exists(ctx, "test:lease:a").Val() != 1 {
			t.Fatal("stale worker removed another lease")
		}
		must(t, r.ZAdd(ctx, "test:pool2", redis.Z{Score: 1, Member: "a"}).Err())
		n, err := claim.Run(ctx, r, []string{"test:pool2", "test:lease:c", "test:lease:d"}, "token", 1000, "a", "missing").Int()
		must(t, err)
		if n != 0 || r.ZCard(ctx, "test:pool2").Val() != 1 {
			t.Fatal("partial proposal mutated pool")
		}
	})
	t.Run("durable_tickets_redis_loss_and_concurrent_workers", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 20)
		for _, u := range users {
			a, err := s.Enqueue(ctx, u.ID, f.game.ID, "asia")
			must(t, err)
			b, err := s.Enqueue(ctx, u.ID, f.game.ID, "asia")
			must(t, err)
			if a.ID != b.ID {
				t.Fatal("duplicate active tickets")
			}
		}
		must(t, r.FlushDB(ctx).Err())
		var wg sync.WaitGroup
		errs := make(chan error, 6)
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := s.MatchOnce(ctx); err != nil {
					errs <- err
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			must(t, err)
		}
		var tickets []model.Ticket
		must(t, db.Find(&tickets).Error)
		if len(tickets) != 20 {
			t.Fatal("lost ticket")
		}
		rooms := map[string]int{}
		for _, ticket := range tickets {
			if ticket.Status != "matched" || ticket.RoomID == nil {
				t.Fatalf("unassigned %+v", ticket)
			}
			rooms[*ticket.RoomID]++
		}
		if len(rooms) != 10 {
			t.Fatal("duplicate match rooms")
		}
		for _, n := range rooms {
			if n != 2 {
				t.Fatal("partial assignment")
			}
		}
		for _, u := range users {
			var fresh model.User
			must(t, db.First(&fresh, u.ID).Error)
			if fresh.CurrentRoomID == nil || fresh.ActiveTicketID != nil {
				t.Fatal("player assignment inconsistent")
			}
		}
	})
	t.Run("cancel_match_race_and_expiration", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 12)
		tickets := []model.Ticket{}
		for _, u := range users {
			ticket, err := s.Enqueue(ctx, u.ID, f.game.ID, "asia")
			must(t, err)
			tickets = append(tickets, ticket)
		}
		var wg sync.WaitGroup
		errs := make(chan error, 20)
		for i, ticket := range tickets {
			if i%2 == 0 {
				wg.Add(1)
				go func(ticket model.Ticket) {
					defer wg.Done()
					err := s.CancelTicket(ctx, ticket.UserID, ticket.ID)
					if err != nil && domainStatus(err) != 409 {
						errs <- err
					}
				}(ticket)
			}
		}
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := s.MatchOnce(ctx); err != nil {
					errs <- err
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			must(t, err)
		}
		must(t, s.MatchOnce(ctx))
		for _, ticket := range tickets {
			var fresh model.Ticket
			var u model.User
			must(t, db.First(&fresh, "id = ?", ticket.ID).Error)
			must(t, db.First(&u, ticket.UserID).Error)
			if fresh.Status == "canceled" && u.CurrentRoomID != nil {
				t.Fatal("canceled user assigned")
			}
			if fresh.Status == "matched" && (u.CurrentRoomID == nil || u.ActiveTicketID != nil) {
				t.Fatal("matched user inconsistent")
			}
		}
		var queued []model.Ticket
		must(t, db.Where("status = ?", "queued").Find(&queued).Error)
		for _, ticket := range queued {
			must(t, db.Model(&ticket).Update("expires_at", time.Now().Add(-time.Second)).Error)
		}
		must(t, s.MatchOnce(ctx))
		var count int64
		must(t, db.Model(&model.User{}).Where("active_ticket_id IS NOT NULL").Count(&count).Error)
		if count != 0 {
			t.Fatal("expired queue pointer leaked")
		}
	})
	t.Run("worker_crash_lease_timeout_recovers_assignment", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 2)
		tickets := []model.Ticket{}
		for _, u := range users {
			ticket, err := s.Enqueue(ctx, u.ID, f.game.ID, "asia")
			must(t, err)
			tickets = append(tickets, ticket)
		}
		body, err := os.ReadFile("../../internal/service/scripts/claim.lua")
		must(t, err)
		key := fmt.Sprintf("gl:queue:%d:asia", f.game.ID)
		n, err := redis.NewScript(string(body)).Run(ctx, r, []string{key, "gl:lease:" + tickets[0].ID, "gl:lease:" + tickets[1].ID}, "crashed-worker", 180, tickets[0].ID, tickets[1].ID).Int()
		must(t, err)
		if n != 1 {
			t.Fatal("failed reservation")
		}
		must(t, s.MatchOnce(ctx))
		var count int64
		must(t, db.Model(&model.Room{}).Count(&count).Error)
		if count != 0 {
			t.Fatal("live lease ignored")
		}
		time.Sleep(220 * time.Millisecond)
		must(t, s.MatchOnce(ctx))
		must(t, db.Model(&model.Room{}).Count(&count).Error)
		if count != 1 {
			t.Fatal("expired lease did not recover")
		}
	})
	t.Run("outbox_retries_after_redis_failure_with_stable_event_id", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 2)
		room := f.room(t, users, 2)
		bad := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 20 * time.Millisecond, MaxRetries: -1})
		defer bad.Close()
		broken := *s
		broken.Redis = bad
		_, err := broken.SendMessage(ctx, users[0].ID, room.ID, uuid.NewString(), "durable through Redis outage")
		must(t, err)
		if broken.DispatchOnce(ctx) == nil {
			t.Fatal("Redis failure not surfaced")
		}
		var pending int64
		must(t, db.Model(&model.Outbox{}).Where("delivered_at IS NULL").Count(&pending).Error)
		if pending == 0 {
			t.Fatal("lost pending events")
		}
		sub := r.Subscribe(ctx, service.EventChannel)
		defer sub.Close()
		_, err = sub.Receive(ctx)
		must(t, err)
		must(t, s.DispatchOnce(ctx))
		var row model.Outbox
		must(t, db.First(&row).Error)
		first, err := sub.ReceiveMessage(ctx)
		must(t, err)
		var envelope service.Dispatch
		must(t, json.Unmarshal([]byte(first.Payload), &envelope))
		if envelope.Event.ID != row.EventID {
			t.Fatal("wrong event id")
		}
		must(t, db.Model(&row).Update("delivered_at", nil).Error)
		must(t, s.DispatchOnce(ctx))
		must(t, db.Model(&model.Outbox{}).Where("delivered_at IS NULL").Count(&pending).Error)
		if pending != 0 {
			t.Fatal("retry failed")
		}
	})
	t.Run("websocket_auth_ack_presence_and_reconnect_history", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 2)
		room := f.room(t, users, 2)
		workerCtx, stop := context.WithCancel(ctx)
		hub := realtime.New(s)
		ready := make(chan error, 1)
		done := make(chan struct{})
		go func() { hub.Run(workerCtx, ready); close(done) }()
		must(t, <-ready)
		var workers sync.WaitGroup
		workers.Add(1)
		go func() { defer workers.Done(); s.RunOutboxWorker(workerCtx) }()
		server := httptest.NewServer(httpapi.New(s, hub))
		defer server.Close()
		defer func() { stop(); hub.CloseAll(); <-done; workers.Wait() }()
		url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"
		dial := func(uid uint64) *websocket.Conn {
			t.Helper()
			headers := http.Header{"Origin": []string{c.Origin}, "Authorization": []string{"Bearer " + f.token(t, uid)}}
			conn, res, err := websocket.DefaultDialer.Dial(url, headers)
			if err != nil {
				t.Fatalf("dial: %v %v", err, res)
			}
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			var connected service.Event
			must(t, conn.ReadJSON(&connected))
			if connected.Type != "connected" {
				t.Fatal("missing connected event")
			}
			return conn
		}
		_, res, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": []string{"http://evil.test"}})
		if err == nil || res.StatusCode != 403 {
			t.Fatal("cross-origin WS accepted")
		}
		a := dial(users[0].ID)
		defer a.Close()
		b := dial(users[1].ID)
		online, err := s.Presence(ctx, []uint64{users[0].ID, users[1].ID})
		must(t, err)
		if !online[users[0].ID] || !online[users[1].ID] {
			t.Fatal("presence missing")
		}
		clientID := uuid.NewString()
		must(t, a.WriteJSON(map[string]string{"type": "chat.send", "room_id": room.ID, "client_id": clientID, "content": "live hello"}))
		readUntil := func(conn *websocket.Conn, kind string) service.Event {
			t.Helper()
			for i := 0; i < 20; i++ {
				var event service.Event
				must(t, conn.ReadJSON(&event))
				if event.Type == kind {
					return event
				}
			}
			t.Fatal("event not received")
			return service.Event{}
		}
		ack := readUntil(a, "chat.ack")
		var sent model.Message
		must(t, json.Unmarshal(ack.Data, &sent))
		if sent.ClientID != clientID || sent.ID == 0 {
			t.Fatal("ACK before persistence")
		}
		received := readUntil(b, "message.created")
		var live model.Message
		must(t, json.Unmarshal(received.Data, &live))
		if live.ID != sent.ID {
			t.Fatal("wrong broadcast")
		}
		must(t, b.Close())
		deadline := time.Now().Add(3 * time.Second)
		for {
			online, err = s.Presence(ctx, []uint64{users[1].ID})
			must(t, err)
			if !online[users[1].ID] {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("disconnect presence leaked")
			}
			time.Sleep(20 * time.Millisecond)
		}
		offline, err := s.SendMessage(ctx, users[0].ID, room.ID, uuid.NewString(), "while offline")
		must(t, err)
		b = dial(users[1].ID)
		defer b.Close()
		history, err := s.Messages(ctx, users[1].ID, room.ID, sent.ID, 100)
		must(t, err)
		if len(history) != 1 || history[0].ID != offline.ID {
			t.Fatal("reconnect lost message")
		}
		second := dial(users[1].ID)
		defer second.Close()
		must(t, b.Close())
		time.Sleep(60 * time.Millisecond)
		online, err = s.Presence(ctx, []uint64{users[1].ID})
		must(t, err)
		if !online[users[1].ID] {
			t.Fatal("one tab disconnect made other tab offline")
		}
	})
	t.Run("game_management_and_disabled_game_rejection", func(t *testing.T) {
		f.reset(t)
		users := f.users(t, 1)
		f.game.Enabled = false
		_, err := s.SaveGame(ctx, f.game)
		must(t, err)
		_, err = s.Enqueue(ctx, users[0].ID, f.game.ID, "asia")
		if domainStatus(err) != 409 {
			t.Fatal("queued disabled game")
		}
		games, err := s.Games(ctx, false)
		must(t, err)
		if len(games) != 0 {
			t.Fatal("disabled game publicly listed")
		}
		games, err = s.Games(ctx, true)
		must(t, err)
		if len(games) != 1 {
			t.Fatal("admin cannot list disabled game")
		}
		sort.Slice(games, func(i, j int) bool { return games[i].ID < games[j].ID })
	})
}
