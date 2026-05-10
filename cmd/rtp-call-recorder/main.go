package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/bpaic/rtp-call-recorder/internal/config"
	"github.com/bpaic/rtp-call-recorder/internal/control"
)

func main() {
	cfg, err := config.Parse()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	logger := log.New(os.Stdout, "", log.LstdFlags|log.Lmicroseconds)
	server, err := control.NewServer(cfg, logger)
	if err != nil {
		logger.Fatalf("server init error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Printf(
		"starting rtp call recorder control=%s server_addr=%s output=%s outbox=%s idle_timeout=%s jitter_buffer=%d media_port_range=%d-%d ingest_url=%s",
		cfg.ListenAddr,
		cfg.ServerAddr,
		cfg.OutputDir,
		cfg.OutboxDir,
		cfg.IdleTimeout,
		cfg.JitterDepth,
		cfg.MediaStartPort,
		cfg.MediaEndPort,
		cfg.IngestURL,
	)

	if err := server.Run(ctx); err != nil {
		logger.Fatalf("server stopped with error: %v", err)
	}
}
