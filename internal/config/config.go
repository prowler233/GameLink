package config

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr, DSN, RedisAddr, RedisPassword, JWTSecret, Origin string
	AdminEmail, AdminPassword                              string
	CookieSecure                                           bool
	TokenTTL                                               time.Duration
	TrustedProxies                                         []string
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func Load() (Config, error) {
	c := Config{Addr: env("HTTP_ADDR", ":8080"), DSN: os.Getenv("MYSQL_DSN"), RedisAddr: env("REDIS_ADDR", "localhost:6379"), RedisPassword: os.Getenv("REDIS_PASSWORD"), JWTSecret: os.Getenv("JWT_SECRET"), Origin: strings.TrimRight(env("APP_ORIGIN", "http://localhost:5173"), "/"), AdminEmail: os.Getenv("ADMIN_EMAIL"), AdminPassword: os.Getenv("ADMIN_PASSWORD"), TokenTTL: 12 * time.Hour}
	var err error
	c.CookieSecure, err = strconv.ParseBool(env("COOKIE_SECURE", "false"))
	if err != nil {
		return c, errors.New("COOKIE_SECURE must be true or false")
	}
	if len(c.JWTSecret) < 32 {
		return c, errors.New("JWT_SECRET must contain at least 32 bytes")
	}
	if c.DSN == "" {
		return c, errors.New("MYSQL_DSN is required")
	}
	origin, parseErr := url.Parse(c.Origin)
	if parseErr != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || origin.User != nil {
		return c, errors.New("APP_ORIGIN must be an absolute HTTP(S) origin")
	}
	if raw := os.Getenv("TRUSTED_PROXIES"); raw != "" {
		for _, proxy := range strings.Split(raw, ",") {
			proxy = strings.TrimSpace(proxy)
			_, _, cidrErr := net.ParseCIDR(proxy)
			if net.ParseIP(proxy) == nil && cidrErr != nil {
				return c, errors.New("TRUSTED_PROXIES contains an invalid IP/CIDR")
			}
			c.TrustedProxies = append(c.TrustedProxies, proxy)
		}
	}
	return c, nil
}
