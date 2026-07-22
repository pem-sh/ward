package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/pem-sh/ward/internal/server"
)

func main() {
	addr := os.Getenv("WARD_LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	slog.Info("ward-server listening", "addr", addr)
	if err := http.ListenAndServe(addr, server.New().Routes()); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
