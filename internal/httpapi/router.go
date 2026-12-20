package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gamelink/internal/model"
	"gamelink/internal/realtime"
	"gamelink/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

type API struct {
	S   *service.Service
	Hub *realtime.Hub
}

func New(s *service.Service, hub *realtime.Hub) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	_ = r.SetTrustedProxies(s.Config.TrustedProxies)
	a := &API{S: s, Hub: hub}
	r.Use(a.recoverer(), a.security())
	r.GET("/health/live", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	r.GET("/health/ready", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		db, err := s.DB.DB()
		if err != nil || db.PingContext(ctx) != nil || s.Redis.Ping(ctx).Err() != nil {
			c.JSON(503, gin.H{"status": "unavailable"})
			return
		}
		c.JSON(200, gin.H{"status": "ok"})
	})
	v := r.Group("/api/v1")
	v.POST("/auth/register", a.limit("register", 10, time.Hour), a.register)
	v.POST("/auth/login", a.limit("login", 30, 15*time.Minute), a.login)
	v.GET("/games", a.games)
	v.GET("/rooms", a.rooms)
	v.GET("/rooms/:id", a.room)
	v.GET("/leaderboards/:game", a.leaderboard)
	protected := v.Group("")
	protected.Use(a.authenticate())
	protected.GET("/auth/me", func(c *gin.Context) { c.JSON(200, gin.H{"user": user(c)}) })
	protected.POST("/auth/logout", a.logout)
	protected.GET("/presence", a.presence)
	protected.GET("/ws", a.limit("ws", 30, time.Minute), func(c *gin.Context) { a.Hub.Serve(c.Writer, c.Request, user(c), c.MustGet("expires").(time.Time)) })
	mutations := protected.Group("")
	mutations.Use(a.limit("mutate", 120, time.Minute))
	mutations.POST("/rooms", a.createRoom)
	mutations.POST("/rooms/:id/join", a.joinRoom)
	mutations.POST("/rooms/:id/leave", a.leaveRoom)
	mutations.DELETE("/rooms/:id/members/:uid", a.kick)
	mutations.PUT("/rooms/:id/ready", a.ready)
	mutations.POST("/rooms/:id/start", a.start)
	mutations.POST("/rooms/:id/close", a.close)
	protected.GET("/rooms/:id/messages", a.messages)
	mutations.POST("/rooms/:id/messages", a.sendMessage)
	mutations.POST("/matchmaking/tickets", a.enqueue)
	protected.GET("/matchmaking/tickets/current", a.ticket)
	mutations.DELETE("/matchmaking/tickets/:id", a.cancel)
	admin := mutations.Group("/admin")
	admin.Use(func(c *gin.Context) {
		if user(c).Role != "admin" {
			a.fail(c, service.Forbidden())
			c.Abort()
			return
		}
		c.Next()
	})
	admin.GET("/games", func(c *gin.Context) {
		games, err := s.Games(c.Request.Context(), true)
		if err != nil {
			a.fail(c, err)
			return
		}
		c.JSON(200, gin.H{"items": games})
	})
	admin.POST("/games", a.saveGame)
	admin.PUT("/games/:game", a.saveGame)
	admin.POST("/rooms/:id/results", a.results)
	r.NoRoute(func(c *gin.Context) { a.fail(c, service.NotFound()) })
	return r
}

func user(c *gin.Context) model.User { return c.MustGet("user").(model.User) }
func (a *API) fail(c *gin.Context, err error) {
	var domain *service.Error
	if errors.As(err, &domain) {
		c.JSON(domain.Status, gin.H{"error": gin.H{"code": domain.Code, "message": domain.Message}, "request_id": c.GetString("request_id")})
		return
	}
	var m *mysql.MySQLError
	if errors.As(err, &m) && m.Number == 1062 {
		a.fail(c, service.Conflict("该记录已存在"))
		return
	}
	a.S.Log.Error("request failed", "request_id", c.GetString("request_id"), "path", c.Request.URL.Path, "error", err)
	c.JSON(500, gin.H{"error": gin.H{"code": "internal_error", "message": "服务器暂时无法处理请求"}, "request_id": c.GetString("request_id")})
}

func (a *API) recoverer() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				a.S.Log.Error("panic recovered", "request_id", c.GetString("request_id"), "panic", fmt.Sprint(recovered))
				if !c.Writer.Written() {
					a.fail(c, errors.New("panic"))
				}
				c.Abort()
			}
		}()
		c.Next()
	}
}
func (a *API) security() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := uuid.NewString()
		c.Set("request_id", id)
		c.Header("X-Request-ID", id)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "no-store")
		origin := c.GetHeader("Origin")
		if origin != "" && origin != a.S.Config.Origin {
			a.fail(c, service.Forbidden())
			c.Abort()
			return
		}
		if origin == a.S.Config.Origin {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		}
		if c.Request.Method == "OPTIONS" {
			c.Status(204)
			c.Abort()
			return
		}
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" && c.Request.Method != "GET" {
			a.fail(c, service.Forbidden())
			c.Abort()
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32*1024)
		c.Next()
	}
}

func (a *API) limit(bucket string, n int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := bucket + ":" + c.ClientIP()
		if v, ok := c.Get("user"); ok {
			key = bucket + ":u:" + strconv.FormatUint(v.(model.User).ID, 10)
		}
		ok, err := a.S.Allow(c.Request.Context(), key, n, window)
		if err != nil {
			a.fail(c, service.Unavailable())
			c.Abort()
			return
		}
		if !ok {
			c.Header("Retry-After", strconv.Itoa(int(window.Seconds())))
			a.fail(c, &service.Error{Status: 429, Code: "rate_limited", Message: "操作过于频繁，请稍后重试"})
			c.Abort()
			return
		}
		c.Next()
	}
}

func (a *API) authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := ""
		bearer := c.GetHeader("Authorization")
		if strings.HasPrefix(bearer, "Bearer ") {
			raw = strings.TrimPrefix(bearer, "Bearer ")
		} else {
			raw, _ = c.Cookie("gamelink_session")
			if raw != "" && c.Request.Method != "GET" && c.GetHeader("Origin") != a.S.Config.Origin {
				a.fail(c, service.Forbidden())
				c.Abort()
				return
			}
		}
		u, jti, expires, err := a.S.Authenticate(c.Request.Context(), raw)
		if err != nil {
			a.fail(c, err)
			c.Abort()
			return
		}
		c.Set("user", u)
		c.Set("jti", jti)
		c.Set("expires", expires)
		c.Next()
	}
}

func (a *API) bind(c *gin.Context, out any) bool {
	if !strings.HasPrefix(c.ContentType(), "application/json") {
		a.fail(c, service.Bad("请使用 application/json"))
		return false
	}
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		a.fail(c, service.Bad("请求 JSON 字段或格式无效"))
		return false
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		a.fail(c, service.Bad("请求只能包含一个 JSON 对象"))
		return false
	}
	return true
}
func parseID(raw string) (uint64, error) {
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, service.Bad("ID 必须是正整数")
	}
	return id, nil
}
func (a *API) id(c *gin.Context, key string) (uint64, bool) {
	id, err := parseID(c.Param(key))
	if err != nil {
		a.fail(c, err)
		return 0, false
	}
	return id, true
}

func (a *API) setSession(c *gin.Context, token string) {
	http.SetCookie(c.Writer, &http.Cookie{Name: "gamelink_session", Value: token, Path: "/", MaxAge: int(a.S.Config.TokenTTL.Seconds()), HttpOnly: true, Secure: a.S.Config.CookieSecure, SameSite: http.SameSiteStrictMode})
}
func (a *API) register(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !a.bind(c, &in) {
		return
	}
	u, token, err := a.S.Register(c.Request.Context(), in.Username, in.Email, in.Password)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.setSession(c, token)
	c.JSON(201, gin.H{"user": u, "access_token": token})
}
func (a *API) login(c *gin.Context) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !a.bind(c, &in) {
		return
	}
	if len(in.Password) > 72 {
		a.fail(c, service.Bad("密码过长"))
		return
	}
	u, token, err := a.S.Login(c.Request.Context(), in.Email, in.Password)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.setSession(c, token)
	c.JSON(200, gin.H{"user": u, "access_token": token})
}
func (a *API) logout(c *gin.Context) {
	if err := a.S.Logout(c.Request.Context(), c.GetString("jti"), c.MustGet("expires").(time.Time)); err != nil {
		a.fail(c, err)
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: "gamelink_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.S.Config.CookieSecure, SameSite: http.SameSiteStrictMode})
	a.Hub.CloseUser(user(c).ID)
	c.Status(204)
}
func (a *API) games(c *gin.Context) {
	rows, err := a.S.Games(c.Request.Context(), false)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": rows})
}
func (a *API) saveGame(c *gin.Context) {
	var g model.Game
	if !a.bind(c, &g) {
		return
	}
	status := 201
	if c.Param("game") != "" {
		id, ok := a.id(c, "game")
		if !ok {
			return
		}
		g.ID = id
		status = 200
	} else {
		g.ID = 0
	}
	g, err := a.S.SaveGame(c.Request.Context(), g)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(status, g)
}
func (a *API) room(c *gin.Context) {
	v, err := a.S.Room(c.Request.Context(), c.Param("id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(200, v)
}
func (a *API) rooms(c *gin.Context) {
	var game uint64
	var err error
	if c.Query("game_id") != "" {
		game, err = parseID(c.Query("game_id"))
		if err != nil {
			a.fail(c, err)
			return
		}
	}
	page := 1
	if c.Query("page") != "" {
		page, err = strconv.Atoi(c.Query("page"))
		if err != nil || page < 1 || page > 1000 {
			a.fail(c, service.Bad("page 需要在 1–1000 之间"))
			return
		}
	}
	region := c.Query("region")
	if region != "" && !service.ValidRegion(region) {
		a.fail(c, service.Bad("地区无效"))
		return
	}
	rows, total, err := a.S.Rooms(c.Request.Context(), game, region, page)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": rows, "total": total, "page": page, "page_size": 24})
}
func (a *API) createRoom(c *gin.Context) {
	var in service.CreateRoomInput
	if !a.bind(c, &in) {
		return
	}
	r, err := a.S.CreateRoom(c.Request.Context(), user(c).ID, in)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(201, r)
}
func (a *API) mutation(c *gin.Context, fn func() error) {
	if err := fn(); err != nil {
		a.fail(c, err)
		return
	}
	c.Status(204)
}
func (a *API) joinRoom(c *gin.Context) {
	a.mutation(c, func() error { return a.S.JoinRoom(c.Request.Context(), user(c).ID, c.Param("id")) })
}
func (a *API) leaveRoom(c *gin.Context) {
	a.mutation(c, func() error { return a.S.LeaveRoom(c.Request.Context(), user(c).ID, c.Param("id")) })
}
func (a *API) kick(c *gin.Context) {
	id, ok := a.id(c, "uid")
	if !ok {
		return
	}
	a.mutation(c, func() error { return a.S.KickMember(c.Request.Context(), user(c).ID, id, c.Param("id")) })
}
func (a *API) ready(c *gin.Context) {
	var in struct {
		Ready *bool `json:"ready"`
	}
	if !a.bind(c, &in) {
		return
	}
	if in.Ready == nil {
		a.fail(c, service.Bad("缺少 ready"))
		return
	}
	a.mutation(c, func() error { return a.S.Ready(c.Request.Context(), user(c).ID, c.Param("id"), *in.Ready) })
}
func (a *API) start(c *gin.Context) {
	a.mutation(c, func() error { return a.S.StartRoom(c.Request.Context(), user(c).ID, c.Param("id")) })
}
func (a *API) close(c *gin.Context) {
	a.mutation(c, func() error { return a.S.CloseRoom(c.Request.Context(), user(c).ID, c.Param("id")) })
}
func (a *API) enqueue(c *gin.Context) {
	var in struct {
		GameID uint64 `json:"game_id"`
		Region string `json:"region"`
	}
	if !a.bind(c, &in) {
		return
	}
	ticket, err := a.S.Enqueue(c.Request.Context(), user(c).ID, in.GameID, in.Region)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(201, ticket)
}
func (a *API) ticket(c *gin.Context) {
	ticket, err := a.S.CurrentTicket(c.Request.Context(), user(c).ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ticket": ticket})
}
func (a *API) cancel(c *gin.Context) {
	a.mutation(c, func() error { return a.S.CancelTicket(c.Request.Context(), user(c).ID, c.Param("id")) })
}
func (a *API) messages(c *gin.Context) {
	var after uint64
	var err error
	if c.Query("after_id") != "" {
		after, err = strconv.ParseUint(c.Query("after_id"), 10, 64)
		if err != nil {
			a.fail(c, service.Bad("after_id 无效"))
			return
		}
	}
	limit := 50
	if c.Query("limit") != "" {
		limit, err = strconv.Atoi(c.Query("limit"))
		if err != nil || limit < 1 || limit > 100 {
			a.fail(c, service.Bad("limit 需要在 1–100 之间"))
			return
		}
	}
	rows, err := a.S.Messages(c.Request.Context(), user(c).ID, c.Param("id"), after, limit)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": rows, "has_more": len(rows) == limit})
}
func (a *API) sendMessage(c *gin.Context) {
	var in struct {
		ClientID string `json:"client_id"`
		Content  string `json:"content"`
	}
	if !a.bind(c, &in) {
		return
	}
	msg, err := a.S.SendMessage(c.Request.Context(), user(c).ID, c.Param("id"), in.ClientID, in.Content)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(201, msg)
}
func (a *API) leaderboard(c *gin.Context) {
	game, ok := a.id(c, "game")
	if !ok {
		return
	}
	rows, source, err := a.S.Leaderboard(c.Request.Context(), game)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": rows, "source": source})
}
func (a *API) results(c *gin.Context) {
	var in struct {
		WinnerIDs []uint64 `json:"winner_ids"`
	}
	if !a.bind(c, &in) {
		return
	}
	a.mutation(c, func() error { return a.S.CompleteRoom(c.Request.Context(), c.Param("id"), in.WinnerIDs) })
}
func (a *API) presence(c *gin.Context) {
	parts := strings.Split(c.Query("user_ids"), ",")
	if len(parts) > 100 {
		a.fail(c, service.Bad("最多查询 100 位玩家"))
		return
	}
	ids := []uint64{}
	for _, part := range parts {
		id, err := parseID(part)
		if err != nil {
			a.fail(c, err)
			return
		}
		ids = append(ids, id)
	}
	online, err := a.S.Presence(c.Request.Context(), ids)
	if err != nil {
		a.fail(c, service.Unavailable())
		return
	}
	c.JSON(200, gin.H{"online": online})
}
