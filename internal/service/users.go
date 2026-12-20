package service

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"gamelink/internal/auth"
	"gamelink/internal/config"
	"gamelink/internal/model"
	"github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{3,24}$`)

func New(db *gorm.DB, r *redis.Client, c config.Config, log *slog.Logger) *Service {
	dummy, _ := bcrypt.GenerateFromPassword([]byte("gamelink-timing-placeholder"), bcrypt.DefaultCost)
	return &Service{DB: db, Redis: r, Config: c, Log: log, Tokens: auth.Tokens{Secret: []byte(c.JWTSecret), TTL: c.TokenTTL}, dummyHash: dummy}
}

func validateAccount(username, email, password string) error {
	if !usernamePattern.MatchString(username) {
		return Bad("用户名需要 3–24 位字母、数字或下划线")
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return Bad("邮箱格式不正确")
	}
	if len(password) < 10 || len(password) > 72 {
		return Bad("密码需要 10–72 字节")
	}
	return nil
}

func (s *Service) Register(ctx context.Context, username, email, password string) (model.User, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	username = strings.TrimSpace(username)
	var u model.User
	if err := validateAccount(username, email, password); err != nil {
		return u, "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return u, "", err
	}
	u = model.User{Username: username, Email: email, PasswordHash: string(hash), Role: "user", CreatedAt: time.Now().UTC()}
	if err = s.DB.WithContext(ctx).Create(&u).Error; err != nil {
		var m *mysql.MySQLError
		if errors.As(err, &m) && m.Number == 1062 {
			return u, "", Conflict("用户名或邮箱已注册")
		}
		return u, "", err
	}
	token, err := s.Tokens.Issue(u.ID)
	return u, token, err
}

func (s *Service) Login(ctx context.Context, email, password string) (model.User, string, error) {
	var u model.User
	err := s.DB.WithContext(ctx).Where("email = ?", strings.ToLower(strings.TrimSpace(email))).First(&u).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return u, "", err
	}
	hash := s.dummyHash
	if err == nil {
		hash = []byte(u.PasswordHash)
	}
	passwordErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	if err != nil || passwordErr != nil {
		return model.User{}, "", &Error{401, "invalid_credentials", "邮箱或密码不正确"}
	}
	token, err := s.Tokens.Issue(u.ID)
	return u, token, err
}

func (s *Service) Authenticate(ctx context.Context, raw string) (model.User, string, time.Time, error) {
	var u model.User
	c, id, err := s.Tokens.Parse(raw)
	if err != nil {
		return u, "", time.Time{}, Unauthorized()
	}
	revoked, err := s.Redis.Exists(ctx, "gl:revoked:"+c.ID).Result()
	if err != nil {
		return u, "", time.Time{}, Unavailable()
	}
	if revoked > 0 {
		return u, "", time.Time{}, Unauthorized()
	}
	if err = s.DB.WithContext(ctx).First(&u, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = Unauthorized()
		}
		return u, "", time.Time{}, err
	}
	return u, c.ID, c.ExpiresAt.Time, nil
}

func (s *Service) Logout(ctx context.Context, jti string, expires time.Time) error {
	if ttl := time.Until(expires); ttl > 0 {
		return s.Redis.Set(ctx, "gl:revoked:"+jti, "1", ttl).Err()
	}
	return nil
}

var rateScript = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end; return n`)

func (s *Service) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	n, err := rateScript.Run(ctx, s.Redis, []string{"gl:rate:" + key}, window.Milliseconds()).Int()
	return n <= limit, err
}

func (s *Service) Seed(ctx context.Context) error {
	games := []model.Game{
		{Slug: "valorant", Name: "VALORANT", Genre: "战术竞技", Description: "精准配合，集结你的五人战术小队。", MatchSize: 5, Enabled: true},
		{Slug: "league", Name: "英雄联盟", Genre: "MOBA", Description: "从对线到团战，寻找默契的峡谷队友。", MatchSize: 5, Enabled: true},
		{Slug: "apex", Name: "APEX LEGENDS", Genre: "大逃杀", Description: "三人集结，下一位冠军就是你。", MatchSize: 3, Enabled: true},
	}
	if err := s.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&games).Error; err != nil {
		return err
	}
	if s.Config.AdminEmail == "" {
		return nil
	}
	if err := validateAccount("admin", s.Config.AdminEmail, s.Config.AdminPassword); err != nil {
		return err
	}
	var u model.User
	err := s.DB.WithContext(ctx).Where("email = ?", strings.ToLower(s.Config.AdminEmail)).First(&u).Error
	if err == nil {
		if u.Role != "admin" {
			return errors.New("ADMIN_EMAIL belongs to an ordinary user")
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(s.Config.AdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Create(&model.User{Username: "admin", Email: strings.ToLower(s.Config.AdminEmail), PasswordHash: string(hash), Role: "admin", CreatedAt: time.Now().UTC()}).Error
}
