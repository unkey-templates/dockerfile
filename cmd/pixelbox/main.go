package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/unkey-templates/dockerfile/internal/media"
	"github.com/unkey-templates/dockerfile/internal/server"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-healthcheck" || os.Args[1] == "--healthcheck") {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	configureLog()
	port, err := port()
	if err != nil {
		return err
	}
	// tcp4 binds IPv4 0.0.0.0. A plain "tcp" listen can come back as a dual-stack socket.
	ln, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", port))
	if err != nil {
		return err
	}
	cwebp, dwebp := media.Tools()
	slog.Info("listening", "addr", ln.Addr().String(), "cwebp", cwebp, "dwebp", dwebp)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	handler := server.Handler(server.Config{
		Region:       envOr("UNKEY_REGION", "local"),
		DeploymentID: os.Getenv("UNKEY_DEPLOYMENT_ID"),
	})
	err = server.Serve(ctx, ln, handler)
	if err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	slog.Info("shutdown complete")
	return nil
}

func healthcheck() int {
	portValue, err := port()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Probe(ctx, "http://127.0.0.1:"+portValue+"/healthz"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func port() (string, error) {
	value := os.Getenv("PORT")
	if value == "" {
		return "8080", nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("PORT must be a number from 1 to 65535")
	}
	return strconv.Itoa(n), nil
}

func configureLog() {
	level := slog.LevelInfo
	switch os.Getenv("LOG_LEVEL") {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
