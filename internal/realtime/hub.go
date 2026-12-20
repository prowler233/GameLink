// Copyright (c) 2013 The Gorilla WebSocket Authors. All rights reserved.
// Inspired by examples/chat's single reader / single writer pump pattern.
// GameLink changes: authenticated per-user routing, durable-message ACKs,
// bounded queues, session expiry, Redis presence, and recoverable notifications.
// The upstream BSD-2-Clause notice is in licenses/GORILLA-WEBSOCKET.txt.
package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"gamelink/internal/model"
	"gamelink/internal/service"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type Hub struct {
	s       *service.Service
	mu      sync.RWMutex
	clients map[uint64]map[*client]struct{}
}
type client struct {
	hub     *Hub
	uid     uint64
	id      string
	conn    *websocket.Conn
	send    chan []byte
	done    chan struct{}
	once    sync.Once
	expires time.Time
}

func New(s *service.Service) *Hub { return &Hub{s: s, clients: map[uint64]map[*client]struct{}{}} }
func (c *client) stop()           { c.once.Do(func() { close(c.done); _ = c.conn.Close() }) }
func (c *client) deliver(body []byte) {
	select {
	case <-c.done:
		return
	default:
	}
	select {
	case c.send <- body:
	case <-c.done:
	default:
		c.stop()
	}
}

func (h *Hub) Run(ctx context.Context, ready chan<- error) {
	sub := h.s.Redis.Subscribe(ctx, service.EventChannel)
	_, err := sub.Receive(ctx)
	ready <- err
	if err != nil {
		_ = sub.Close()
		return
	}
	defer sub.Close()
	defer h.CloseAll()
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var d service.Dispatch
			if err := json.Unmarshal([]byte(msg.Payload), &d); err != nil {
				h.s.Log.Error("invalid event envelope", "error", err)
				continue
			}
			body, err := json.Marshal(d.Event)
			if err != nil {
				continue
			}
			h.mu.RLock()
			for _, uid := range d.Targets {
				for c := range h.clients[uid] {
					c.deliver(body)
				}
			}
			h.mu.RUnlock()
		}
	}
}

func (h *Hub) CloseUser(uid uint64) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients[uid] {
		c.stop()
	}
}
func (h *Hub) CloseAll() {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, cs := range h.clients {
		for c := range cs {
			c.stop()
		}
	}
}

func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, u model.User, expires time.Time) {
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, ReadBufferSize: 1024, WriteBufferSize: 1024, CheckOrigin: func(req *http.Request) bool { return req.Header.Get("Origin") == h.s.Config.Origin }}
	h.mu.RLock()
	tooMany := len(h.clients[u.ID]) >= 5
	h.mu.RUnlock()
	if tooMany {
		http.Error(w, "too many connections", 429)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &client{hub: h, uid: u.ID, id: uuid.NewString(), conn: conn, send: make(chan []byte, 64), done: make(chan struct{}), expires: expires}
	h.mu.Lock()
	if len(h.clients[u.ID]) >= 5 {
		h.mu.Unlock()
		c.stop()
		return
	}
	if h.clients[u.ID] == nil {
		h.clients[u.ID] = map[*client]struct{}{}
	}
	h.clients[u.ID][c] = struct{}{}
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	err = h.s.TouchPresence(ctx, u.ID, c.id, false)
	cancel()
	if err != nil {
		h.s.Log.Warn("presence unavailable", "error", err)
	}
	c.reply("connected", map[string]any{"connection_id": c.id, "user_id": u.ID})
	go c.writePump()
	c.readPump()
}

func (c *client) reply(kind string, data any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	body, err := json.Marshal(service.Event{ID: uuid.NewString(), Type: kind, Data: payload, OccurredAt: time.Now().UTC()})
	if err == nil {
		c.deliver(body)
	}
}

func (c *client) readPump() {
	defer func() {
		c.stop()
		h := c.hub
		h.mu.Lock()
		delete(h.clients[c.uid], c)
		if len(h.clients[c.uid]) == 0 {
			delete(h.clients, c.uid)
		}
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := h.s.TouchPresence(ctx, c.uid, c.id, true); err != nil {
			h.s.Log.Warn("presence disconnect deferred to TTL", "error", err)
		}
	}()
	c.conn.SetReadLimit(8192)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error { return c.conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	for {
		_, body, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var in struct {
			Type     string `json:"type"`
			RoomID   string `json:"room_id"`
			ClientID string `json:"client_id"`
			Content  string `json:"content"`
		}
		if err = json.Unmarshal(body, &in); err != nil {
			c.reply("error", map[string]string{"code": "invalid_json", "message": "无效消息"})
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		allowed, limitErr := c.hub.s.Allow(ctx, "chat:"+strconv.FormatUint(c.uid, 10), 30, 10*time.Second)
		if limitErr != nil || !allowed {
			cancel()
			c.reply("error", map[string]string{"client_id": in.ClientID, "code": "rate_limited", "message": "发送过于频繁，请稍后重试"})
			continue
		}
		if in.Type != "chat.send" {
			cancel()
			c.reply("error", map[string]string{"client_id": in.ClientID, "code": "unknown_type", "message": "未知消息类型"})
			continue
		}
		msg, sendErr := c.hub.s.SendMessage(ctx, c.uid, in.RoomID, in.ClientID, in.Content)
		cancel()
		if sendErr != nil {
			code, message := "internal_error", "消息暂未发送，请重试"
			var domain *service.Error
			if errors.As(sendErr, &domain) {
				code, message = domain.Code, domain.Message
			} else {
				c.hub.s.Log.Error("chat write failed", "error", sendErr)
			}
			c.reply("error", map[string]string{"client_id": in.ClientID, "code": code, "message": message})
			continue
		}
		c.reply("chat.ack", msg)
	}
}

func (c *client) writePump() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	defer c.stop()
	expiry := time.NewTimer(max(time.Millisecond, time.Until(c.expires)))
	defer expiry.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-expiry.C:
			return
		case body := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.TextMessage, body); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err := c.hub.s.TouchPresence(ctx, c.uid, c.id, false)
			cancel()
			if err != nil {
				c.hub.s.Log.Warn("presence heartbeat failed", "error", err)
			}
		}
	}
}
