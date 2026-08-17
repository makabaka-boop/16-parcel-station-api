package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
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
