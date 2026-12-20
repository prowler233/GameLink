package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"gamelink/internal/config"
	"gamelink/internal/httpapi"
	"gamelink/internal/realtime"
	"gamelink/internal/service"
	"gamelink/internal/webui"
	"gamelink/migrations"
	driver "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
func run(log *slog.Logger) error {
	migrateOnly := flag.Bool("migrate-only", false, "apply SQL migrations and exit")
	flag.Parse()
	c, err := config.Load()
	if err != nil {
		return err
	}
	dsn, err := driver.ParseDSN(c.DSN)
	if err != nil {
		return errors.New("invalid MYSQL_DSN")
	}
	dsn.ParseTime = true
	dsn.Loc = time.UTC
	dsn.Timeout = 5 * time.Second
	dsn.ReadTimeout = 10 * time.Second
	dsn.WriteTimeout = 10 * time.Second
	db, err := gorm.Open(mysql.Open(dsn.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(40)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	setupCtx, setupCancel := context.WithTimeout(ctx, 60*time.Second)
	defer setupCancel()
	if err = migrations.Apply(setupCtx, sqlDB); err != nil {
		return err
	}
	if *migrateOnly {
		log.Info("migrations applied")
		return nil
	}
	r := redis.NewClient(&redis.Options{Addr: c.RedisAddr, Password: c.RedisPassword, DialTimeout: 3 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second})
	defer r.Close()
	if err = r.Ping(setupCtx).Err(); err != nil {
		return err
	}
	s := service.New(db, r, c, log)
	if err = s.Seed(setupCtx); err != nil {
		return err
	}
	hub := realtime.New(s)
	ready := make(chan error, 1)
	var wg sync.WaitGroup
	workerCtx, stopWorkers := context.WithCancel(ctx)
	defer stopWorkers()
	wg.Add(1)
	go func() { defer wg.Done(); hub.Run(workerCtx, ready) }()
	if err = <-ready; err != nil {
		stopWorkers()
		wg.Wait()
		return err
	}
	wg.Add(2)
	go func() { defer wg.Done(); s.RunMatchWorker(workerCtx) }()
	go func() { defer wg.Done(); s.RunOutboxWorker(workerCtx) }()
	var handler http.Handler = httpapi.New(s, hub)
	if dir := os.Getenv("WEB_DIR"); dir != "" {
		handler, err = webui.Handler(handler, dir)
		if err != nil {
			stopWorkers()
			hub.CloseAll()
			wg.Wait()
			return err
		}
	}
	server := &http.Server{Addr: c.Addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024}
	serverErr := make(chan error, 1)
	go func() {
		log.Info("GameLink ready", "addr", c.Addr, "origin", c.Origin)
		serverErr <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
	case err = <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	shutdownErr := server.Shutdown(shutdownCtx)
	stopWorkers()
	hub.CloseAll()
	wg.Wait()
	if err != nil {
		return err
	}
	return shutdownErr
}
