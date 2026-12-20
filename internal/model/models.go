package model

import "time"

type User struct {
	ID             uint64    `json:"id" gorm:"primaryKey"`
	Username       string    `json:"username"`
	Email          string    `json:"-"`
	PasswordHash   string    `json:"-"`
	Role           string    `json:"role"`
	CurrentRoomID  *string   `json:"current_room_id"`
	ActiveTicketID *string   `json:"active_ticket_id"`
	CreatedAt      time.Time `json:"created_at"`
}

type Game struct {
	ID          uint64    `json:"id" gorm:"primaryKey"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Genre       string    `json:"genre"`
	Description string    `json:"description"`
	MatchSize   int       `json:"match_size"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
}

type Room struct {
	ID        string    `json:"id" gorm:"primaryKey"`
	GameID    uint64    `json:"game_id"`
	OwnerID   uint64    `json:"owner_id"`
	Name      string    `json:"name"`
	Region    string    `json:"region"`
	Capacity  int       `json:"capacity"`
	Status    string    `json:"status"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type RoomMember struct {
	RoomID   string    `json:"room_id" gorm:"primaryKey"`
	UserID   uint64    `json:"user_id" gorm:"primaryKey"`
	Ready    bool      `json:"ready"`
	JoinedAt time.Time `json:"joined_at"`
	Username string    `json:"username" gorm:"->;-:migration"`
	Online   bool      `json:"online" gorm:"-"`
}

type RoomView struct {
	Room
	Game    Game         `json:"game"`
	Members []RoomMember `json:"members"`
}

type Ticket struct {
	ID        string    `json:"id" gorm:"primaryKey"`
	UserID    uint64    `json:"user_id"`
	GameID    uint64    `json:"game_id"`
	Region    string    `json:"region"`
	Rating    int       `json:"rating"`
	Status    string    `json:"status"`
	RoomID    *string   `json:"room_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Message struct {
	ID        uint64    `json:"id" gorm:"primaryKey"`
	RoomID    string    `json:"room_id"`
	UserID    uint64    `json:"user_id"`
	ClientID  string    `json:"client_id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
	Username  string    `json:"username" gorm:"->;-:migration"`
}

type GameStat struct {
	GameID   uint64 `json:"game_id" gorm:"primaryKey"`
	UserID   uint64 `json:"user_id" gorm:"primaryKey"`
	Score    int    `json:"score"`
	Wins     int    `json:"wins"`
	Played   int    `json:"played"`
	Username string `json:"username" gorm:"->;-:migration"`
	Rank     int    `json:"rank" gorm:"-"`
}

type ScoreEntry struct {
	RoomID    string    `json:"room_id" gorm:"primaryKey"`
	UserID    uint64    `json:"user_id" gorm:"primaryKey"`
	GameID    uint64    `json:"game_id"`
	Points    int       `json:"points"`
	Won       bool      `json:"won"`
	CreatedAt time.Time `json:"created_at"`
}

type Outbox struct {
	ID          uint64 `gorm:"primaryKey"`
	EventID     string
	Type        string
	Targets     string
	Payload     string
	CreatedAt   time.Time
	DeliveredAt *time.Time
}

func (Outbox) TableName() string { return "outbox" }
