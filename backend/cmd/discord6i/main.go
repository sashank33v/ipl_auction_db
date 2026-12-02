package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/sashank33v/ipl_auction_db/backend/internal/discord6i"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	// Optional dedicated file only, never modifies or loads the arena .env.
	if p := os.Getenv("DISCORD_ENV_FILE"); p != "" {
		if err := godotenv.Load(p); err != nil {
			log.Fatal("Discord environment file unavailable")
		}
	}
	cfg, e := discord6i.LoadConfig()
	if e != nil {
		log.Fatal(e)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) == 2 && os.Args[1] == "--preflight" {
		q, c := context.WithTimeout(ctx, 30*time.Second)
		defer c()
		_, e := discord6i.NewClient(cfg.BotToken).CheckGuild(q, cfg)
		if e != nil {
			log.Fatal(e)
		}
		log.Print("PASS: Discord bot identity, guild membership and permission preflight")
		return
	}
	pc, e := pgxpool.ParseConfig(cfg.DSN)
	if e != nil {
		log.Fatal("invalid Discord database configuration")
	}
	pc.MaxConns = 4
	pc.MinConns = 0
	pc.ConnConfig.ConnectTimeout = 5 * time.Second
	pool, e := pgxpool.NewWithConfig(ctx, pc)
	if e != nil {
		log.Fatal("Discord database pool unavailable")
	}
	defer pool.Close()
	q, c := context.WithTimeout(ctx, 5*time.Second)
	var ok bool
	e = pool.QueryRow(q, `SELECT to_regclass('discord6i_event_batches') IS NOT NULL`).Scan(&ok)
	c()
	if e != nil || !ok {
		log.Fatal("Discord migration 000012 required")
	}
	client := discord6i.NewClient(cfg.BotToken)
	store := discord6i.Store{Pool: pool}
	q, c = context.WithTimeout(ctx, 5*time.Second)
	e = store.VerifyBoundary(q)
	c()
	if e != nil {
		log.Fatal(e)
	}
	if len(os.Args) == 2 && os.Args[1] == "--p1-check" {
		q, c := context.WithTimeout(ctx, 15*time.Second)
		defer c()
		if e = store.CheckP1(q, cfg.GuildID); e != nil {
			log.Fatal(e)
		}
		log.Print("PASS: restricted role, core write denied, live projections readable")
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--p2-check" {
		q, c = context.WithTimeout(ctx, 3*time.Minute)
		defer c()
		if e = store.CheckP2(q, cfg, client); e != nil {
			log.Fatal(e)
		}
		log.Print("PASS: media inventory and live Discord attachment metadata verified")
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--p3-check" {
		q, c := context.WithTimeout(ctx, 60*time.Second)
		defer c()
		if e = store.CheckP3(q, cfg, client); e != nil {
			log.Fatal(e)
		}
		log.Print("PASS: P3 native components and read-only source authorization")
		return
	}

	if len(os.Args) == 2 && os.Args[1] == "--p7-check" {
		q, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		if e = store.CheckP7(q, cfg, client); e != nil {
			log.Fatal(e)
		}
		log.Print("PASS: P7 live chat/voice permission metadata and access accounting")
		return
	}

	if len(os.Args) == 2 && os.Args[1] == "--p8-check" {
		q, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if e = store.CheckP8(q, cfg.GuildID); e != nil {
			log.Fatal(e)
		}
		log.Print("PASS: P8 persistent lifecycle and delivery integrity")
		return
	}

	metrics := &discord6i.Metrics{}
	worker := &discord6i.Worker{Cfg: cfg, Store: store, Discord: client, Metrics: metrics}
	api := discord6i.API{Cfg: cfg, Store: store, Discord: client}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics)
	mux.Handle("/discord/", api.Handler())
	server := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 50 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 2)
	go func() { done <- worker.Run(ctx) }()
	go func() { done <- server.ListenAndServe() }()
	log.Printf("Discord companion listening on %s", cfg.Listen)
	received := 0
	select {
	case <-ctx.Done():
	case e = <-done:
		received++
		if e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Print("Discord component stopped; shutting down")
		}
	}
	stop()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if server.Shutdown(shutdown) != nil {
		_ = server.Close()
	}
	for received < 2 {
		<-done
		received++
	}
}
