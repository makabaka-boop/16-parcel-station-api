package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"parcelstation/internal/app"
)

const (
	defaultPort = "8121"
	defaultData = "/data"
	defaultDB   = "parcelstation.db"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = defaultData
	}

	// 结构化日志（JSON 输出到 stdout）
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	// 确保 /data 目录存在（容器挂载点）
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		logger.Error("create data dir failed", "dir", dataDir, "err", err)
		os.Exit(1)
	}
	dbPath := dataDir + "/" + defaultDB

	store, err := app.Open(dbPath)
	if err != nil {
		logger.Error("open store failed", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	svc := app.NewService(store)
	api := app.NewAPI(svc)
	router := app.NewRouter(api, logger)

	addr := ":" + port
	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// 超时未取提醒：后台周期生成提醒任务（间隔与超时阈值可通过环境变量配置）
	remindInterval := 60 * time.Minute
	if v := os.Getenv("REMIND_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			remindInterval = d
		}
	}
	remindOverdue := 72
	if v := os.Getenv("REMIND_OVERDUE_HOURS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			remindOverdue = n
		}
	}
	stopReminders := make(chan struct{})
	go func() {
		ticker := time.NewTicker(remindInterval)
		defer ticker.Stop()
		// 启动后先执行一次
		runReminders(context.Background(), svc, remindOverdue, logger)
		for {
			select {
			case <-ticker.C:
				runReminders(context.Background(), svc, remindOverdue, logger)
			case <-stopReminders:
				return
			}
		}
	}()

	// 优雅关闭
	go func() {
		logger.Info("server starting", "addr", addr, "db", dbPath)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	logger.Info("shutting down...")

	close(stopReminders)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("shutdown error", "err", err)
	}
	if err := store.Close(); err != nil {
		logger.Error("store close error", "err", err)
	}
	logger.Info("server stopped")
}

// runReminders 执行一次超时提醒生成，记录结果日志
func runReminders(ctx context.Context, svc *app.Service, overdueHours int, logger *slog.Logger) {
	n, err := svc.GenerateReminders(ctx, overdueHours, "reminder-cron")
	if err != nil {
		logger.Error("generate reminders failed", "err", err)
		return
	}
	if n > 0 {
		logger.Info("reminders generated", "count", n, "overdue_hours", overdueHours)
	}
}
