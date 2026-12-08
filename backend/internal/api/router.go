package api

import (
	"github.com/sashank33v/ipl_auction_db/backend/internal/observability"
	"net/http"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"

	"github.com/go-chi/chi/v5"
	"github.com/sashank33v/ipl_auction_db/backend/internal/handlers"
	appmiddleware "github.com/sashank33v/ipl_auction_db/backend/internal/middleware"
	"github.com/sashank33v/ipl_auction_db/backend/internal/services"
)

func NewRouter(frontendURL string, authHandler *handlers.AuthHandler, meHandler *handlers.MeHandler, roomHandler *handlers.RoomHandler, participantHandler *handlers.RoomParticipantHandler, teamHandler *handlers.TeamHandler, playerHandler *handlers.PlayerHandler, roomPlayerHandler *handlers.RoomPlayerHandler, auctionHandler *handlers.AuctionHandler, bidHandler *handlers.BidHandler, squadHandler *handlers.SquadHandler, nominationHandler *handlers.UnsoldNominationHandler, eventHandler *handlers.AuctionEventHandler, sessionService *services.SessionService, userService *services.UserService, realtimeHandler *handlers.RealtimeHandler, analytics ...*handlers.AdminAnalyticsHandler) http.Handler {
	r := chi.NewRouter()

	r.Use(chimiddleware.RequestID)
	r.Use(observability.HTTP(func(req *http.Request) string {
		if rc := chi.RouteContext(req.Context()); rc != nil {
			return rc.RoutePattern()
		}
		return ""
	}))
	r.Use(appmiddleware.CORS(frontendURL))
	r.Use(appmiddleware.WriteOrigin(frontendURL))
	r.Use(appmiddleware.Logger)
	r.Use(appmiddleware.Recovery)

	// Optional, loopback-only Discord presence bridge.
	r.Get("/internal/discord6i/presence/{roomID}", realtimeHandler.Discord6IPresence)

	// Player portraits are public static assets; no session is required.
	photoHandler := playerPhotoHandler(playerPhotoDirectory())
	r.Get("/assets/players/{filename}", photoHandler)
	r.Head("/assets/players/{filename}", photoHandler)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"healthy"}`))
	})

	r.Route("/auth", func(r chi.Router) {
		r.Use(chimiddleware.Timeout(30 * time.Second))
		r.With(appmiddleware.AuthRateLimit(5, time.Minute)).
			Post("/register", authHandler.Register)
		r.With(appmiddleware.AuthRateLimit(10, time.Minute)).
			Post("/login", authHandler.Login)
		r.Post("/logout", authHandler.Logout)
		r.Get("/options", authHandler.AuthOptions)
		r.With(appmiddleware.AuthRateLimit(8, time.Minute)).Post("/google/start", authHandler.GoogleStart)
		r.With(appmiddleware.AuthRateLimit(20, time.Minute)).Get("/google/callback", authHandler.GoogleCallback)
		r.With(appmiddleware.AuthRateLimit(8, time.Minute)).Post("/google/finish", authHandler.GoogleFinish)
		r.With(appmiddleware.AuthRateLimit(5, time.Minute)).Post("/password/forgot", authHandler.ForgotPassword)
		r.With(appmiddleware.AuthRateLimit(5, time.Minute)).Post("/password/reset", authHandler.ResetPassword)
		r.With(appmiddleware.AuthRateLimit(5, time.Minute)).Post("/password/change", authHandler.ChangePassword)
		r.With(appmiddleware.AuthRateLimit(5, time.Minute)).Post("/username/change", authHandler.ChangeUsername)
	})

	// A WebSocket connection must not inherit the REST 30-second timeout.
	r.With(appmiddleware.Auth(sessionService)).Get("/ws/auctions/{auctionID}", realtimeHandler.ServeHTTP)
	r.Group(func(r chi.Router) {
		r.Use(chimiddleware.Timeout(30 * time.Second))
		r.Use(appmiddleware.Auth(sessionService))

		r.Get("/auth/me", meHandler.GetMe)

		if len(analytics) > 0 && analytics[0] != nil {
			a := analytics[0]
			r.Post("/activity/heartbeat", a.Heartbeat)
			r.Group(func(r chi.Router) {
				r.Use(appmiddleware.AdminOnly(userService.IsAdmin))
				r.Use(appmiddleware.AuthRateLimit(120, time.Minute))
				r.Get("/admin/analytics", a.Page)
				r.Get("/admin/analytics/overview", a.Overview)
				r.Get("/admin/analytics/live", a.Live)
				r.Get("/admin/analytics/app.js", a.Script)
				r.Get("/admin/analytics/styles.css", a.Styles)
			})
		}

		r.Route("/rooms", func(r chi.Router) {
			r.Post("/", roomHandler.CreateRoom)
			r.Get("/", roomHandler.GetAllRooms)
			r.Get("/{id}", roomHandler.GetRoomByID)
			r.Put("/{id}", roomHandler.UpdateRoom)
			r.Delete("/{id}", roomHandler.DeleteRoom)

			r.Post("/join", participantHandler.JoinRoom)
			r.Get("/{id}/participants", participantHandler.GetRoomParticipants)

			r.Get("/{roomID}/teams", teamHandler.GetTeamsByRoom)
			r.Put("/{roomID}/franchise", teamHandler.ChangeOwnFranchise)
			r.Get(
				"/{roomID}/participants/{participantID}/team",
				teamHandler.GetTeamByParticipant,
			)

			r.Post("/players", roomPlayerHandler.AddPlayerToRoom)
			r.Get("/{roomID}/players", roomPlayerHandler.GetPlayersByRoom)
			r.Post("/{roomID}/players/queue", roomPlayerHandler.PrepareAuctionQueue)
			r.Get(
				"/{roomID}/players/status/{status}",
				roomPlayerHandler.GetPlayersByStatus,
			)
			r.Get(
				"/{roomID}/players/category/{category}",
				roomPlayerHandler.GetAvailablePlayersByCategory,
			)

			r.Post("/{roomID}/auction", auctionHandler.CreateAuction)
			r.Get("/{roomID}/auction", auctionHandler.GetAuctionByRoom)

			r.Get("/{roomID}/squads", squadHandler.GetSquadsByRoom)
			r.Post("/{roomID}/auction/start", auctionHandler.StartAuction)
		})

		r.Route("/participants", func(r chi.Router) {
			r.Get("/{id}", participantHandler.GetParticipantByID)
		})

		r.Route("/teams", func(r chi.Router) {
			r.Post("/", teamHandler.CreateTeam)
			r.Get("/{id}", teamHandler.GetTeamByID)
			r.Get("/{teamID}/squad", squadHandler.GetSquadByTeam)
		})

		r.Route("/players", func(r chi.Router) {
			r.Get("/", playerHandler.GetAllPlayers)
			r.Get("/{id}", playerHandler.GetPlayerByID)
			// Master player dataset is read-only for all application users.
		})

		r.Route("/admin/players", func(r chi.Router) {
			r.Use(appmiddleware.AdminOnly(userService.IsAdmin))
			r.Get("/", playerHandler.GetAllPlayers)
			r.Get("/{id}", playerHandler.GetPlayerByID)
		})

		r.Route("/room-players", func(r chi.Router) {
			r.Get("/{id}", roomPlayerHandler.GetRoomPlayerByID)
		})

		r.Route("/auctions", func(r chi.Router) {
			r.Get("/{id}", auctionHandler.GetAuctionByID)

			r.Post("/{roomID}", auctionHandler.CreateAuction)

			r.Get("/{auctionID}/bids", bidHandler.GetAuctionBids)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/bids", bidHandler.PlaceBid)
			r.Get(
				"/{auctionID}/bids/request/{requestID}",
				bidHandler.GetBidByRequestID,
			)

			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/unsold/open", nominationHandler.OpenRound)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/unsold/nominate", nominationHandler.Nominate)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/unsold/lock", nominationHandler.LockRound)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/unsold/start", nominationHandler.StartMiniAuction)
			r.Get("/{auctionID}/unsold/rounds/{roundNumber}/state", nominationHandler.RoundState)

			r.Get(
				"/{auctionID}/unsold/rounds/{roundNumber}",
				nominationHandler.GetNominationsByRound,
			)
			r.Get(
				"/{auctionID}/unsold/rounds/{roundNumber}/teams/{teamID}",
				nominationHandler.GetNominationsByTeamAndRound,
			)

			r.Get(
				"/{auctionID}/events/{sequenceNumber}",
				eventHandler.GetEventBySequence,
			)
			r.Get(
				"/{auctionID}/events",
				eventHandler.GetEventsAfterSequence,
			)
			// Main queue nominations are now server-driven.
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/recover/resume", auctionHandler.ResumeRecoveredAuction)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/complete", auctionHandler.CompleteAuction)
			r.Get("/{auctionID}/results", auctionHandler.AuctionResults)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/skip", auctionHandler.SkipPlayer)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/skip/cancel", auctionHandler.CancelSkip)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/pause", auctionHandler.PauseAuction)
			r.With(realtimeHandler.RequirePresence).Post("/{auctionID}/resume", auctionHandler.ResumeAuction)
		})
		r.Get("/bids/{id}", bidHandler.GetBidByID)

		r.Route("/squads", func(r chi.Router) {
			r.Get("/{id}", squadHandler.GetSquadByID)
		})
	})

	return r
}
