package main

import (
	"context"
	"errors"
	"github.com/sashank33v/ipl_auction_db/backend/internal/observability"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/sashank33v/ipl_auction_db/backend/internal/api"
	"github.com/sashank33v/ipl_auction_db/backend/internal/config"
	"github.com/sashank33v/ipl_auction_db/backend/internal/database"
	"github.com/sashank33v/ipl_auction_db/backend/internal/handlers"
	"github.com/sashank33v/ipl_auction_db/backend/internal/outbox"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"github.com/sashank33v/ipl_auction_db/backend/internal/rooms"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	db, err := database.ConnectDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Database connection error: %v", err)
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	observability.Start(ctx, db)
	actors := rooms.NewManager(ctx)
	txManager := database.NewTransactionManager(db)
	bidWorkflowService := services.NewBidWorkflowService(txManager)
	bidWorkflowService.SetCommandManager(actors)
	userRepo := repository.NewUserRepository(db)
	sessionRepo := repository.NewSessionRepository(db)
	roomRepo := repository.NewRoomRepository(db)
	participantRepo := repository.NewRoomParticipantRepository(db)
	teamRepo := repository.NewTeamRepository(db)
	playerRepo := repository.NewPlayerRepository(db)
	roomPlayerRepo := repository.NewRoomPlayerRepository(db)
	auctionRepo := repository.NewAuctionRepository(db)
	bidRepo := repository.NewBidRepository(db)
	squadRepo := repository.NewSquadRepository(db)
	nominationRepo := repository.NewUnsoldNominationRepository(db)
	eventRepo := repository.NewAuctionEventRepository(db)

	userService := services.NewUserService(userRepo)
	sessionService := services.NewSessionService(sessionRepo)
	roomService := services.NewRoomService(txManager, roomRepo)
	participantService := services.NewRoomParticipantService(txManager, participantRepo, roomRepo)
	teamService := services.NewTeamService(txManager, teamRepo, roomRepo, participantRepo)
	playerService := services.NewPlayerService(playerRepo)
	roomPlayerService := services.NewRoomPlayerService(txManager, roomPlayerRepo, roomRepo, playerRepo)
	auctionService := services.NewAuctionService(txManager, auctionRepo, roomRepo, participantService, teamService)
	auctionService.SetCommandManager(actors)
	bidService := services.NewBidService(bidRepo, auctionRepo)
	squadService := services.NewSquadService(squadRepo, teamRepo)
	nominationService := services.NewUnsoldNominationService(nominationRepo)
	eventService := services.NewAuctionEventService(eventRepo, auctionRepo)

	authHandler := handlers.NewAuthHandler(userService, sessionService)
	authHandler.SetSecureCookies(
		strings.EqualFold(strings.TrimSpace(cfg.AppEnv), "production"),
	)
	authHandler.ConfigureAuthExtras(ctx, db, cfg.FrontendURL)
	meHandler := handlers.NewMeHandler(userService)
	roomHandler := handlers.NewRoomHandler(roomService)
	participantHandler := handlers.NewRoomParticipantHandler(participantService)
	teamHandler := handlers.NewTeamHandler(teamService, participantService)
	playerHandler := handlers.NewPlayerHandler(playerService)
	roomPlayerHandler := handlers.NewRoomPlayerHandler(roomPlayerService, participantService, roomService)
	auctionHandler := handlers.NewAuctionHandler(auctionService, participantService, roomService)
	bidHandler := handlers.NewBidHandler(bidService, auctionService, participantService, teamService, bidWorkflowService)
	squadHandler := handlers.NewSquadHandler(squadService, teamService, participantService)
	nominationHandler := handlers.NewUnsoldNominationHandler(nominationService, auctionService, participantService)
	eventHandler := handlers.NewAuctionEventHandler(eventService, auctionService, participantService)

	outboxHub := outbox.NewHub()
	outboxRepo := repository.NewOutboxDispatchRepository(db)
	outboxCheckCtx, outboxCheckCancel := context.WithTimeout(ctx, 5*time.Second)
	outboxCheckErr := outboxRepo.CheckSchema(outboxCheckCtx)
	outboxCheckCancel()
	if outboxCheckErr != nil {
		log.Fatalf("Outbox schema check failed (apply migration 000010): %v", outboxCheckErr)
	}
	realtimeHandler := handlers.NewRealtimeHandler(ctx, repository.NewRealtimeRepository(db), sessionService, bidHandler, auctionService, cfg.FrontendURL)
	realtimeHandler.SetOutboxHub(outboxHub)
	participantHandler.SetPresence(realtimeHandler)
	var analyticsHandler *handlers.AdminAnalyticsHandler
	analyticsDone := make(chan struct{})
	var analyticsService *services.AdminAnalyticsService
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ARENA_ADMIN_ANALYTICS_ENABLED")), "true") {
		analyticsDB, analyticsErr := database.OpenAnalytics(ctx, db, os.Getenv("ARENA_ADMIN_ANALYTICS_DATABASE_URL"))
		if analyticsErr != nil {
			log.Print("Admin analytics disabled: ", analyticsErr)
		} else {
			defer analyticsDB.Close()
			analyticsService = services.NewAdminAnalyticsService(repository.NewAdminAnalyticsRepository(analyticsDB), realtimeHandler.AnalyticsPresence)
			analyticsHandler = handlers.NewAdminAnalyticsHandler(analyticsService)
			log.Print("Admin analytics enabled with isolated pool")
		}
	}
	router := api.NewRouter(cfg.FrontendURL, authHandler, meHandler, roomHandler, participantHandler, teamHandler, playerHandler, roomPlayerHandler, auctionHandler, bidHandler, squadHandler, nominationHandler, eventHandler, sessionService, userService, realtimeHandler, analyticsHandler)

	server := &http.Server{
		Addr:              ":" + cfg.ServerPort,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	engine := services.NewAuctionEngineService(txManager, repository.NewAuctionEngineRepository(db))
	engine.SetCommandManager(actors)
	recoveryCtx, recoveryCancel := context.WithTimeout(ctx, 10*time.Second)
	recovered, err := engine.RecoverOnStartup(recoveryCtx)
	recoveryCancel()
	if err != nil {
		log.Fatalf("Auction recovery gate failed: %v", err)
	}
	log.Printf("Auction engine started; %d interrupted auctions require host resume", recovered)
	if analyticsService != nil {
		go func() { defer close(analyticsDone); analyticsService.Run(ctx) }()
	} else {
		close(analyticsDone)
	}
	engineDone := make(chan struct{})
	go func() { defer close(engineDone); engine.Run(ctx) }()
	outboxDone := make(chan struct{})
	go func() {
		defer close(outboxDone)
		outbox.Run(ctx, outboxRepo, outboxHub.Publish)
	}()
	go func() {
		log.Printf("Server starting on port http://localhost:%s", cfg.ServerPort)

		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Server error: %v", err)
		}
	}()
	<-ctx.Done()

	log.Println("Shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown failed: %v", err)
		if closeErr := server.Close(); closeErr != nil {
			log.Printf("Forced server close failed: %v", closeErr)
		}
	}

	realtimeHandler.Close()
	<-engineDone
	<-outboxDone
	<-analyticsDone
	actors.Close()
	log.Println("Server stopped")
}
