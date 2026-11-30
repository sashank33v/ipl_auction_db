package handlers

import (
	"context"
	"testing"

	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
)

func TestPresenceLifecycle(t *testing.T) {
	root, stop := context.WithCancel(context.Background())
	defer stop()

	h := &RealtimeHandler{
		ctx:         root,
		connections: make(map[string]*liveConnection),
	}

	key := "room:user"

	if h.presenceStatus("room", "user") != "DISCONNECTED" {
		t.Fatal("initial presence must be offline")
	}

	ctx1, cancel1 := context.WithCancel(root)
	defer cancel1()

	first := &liveConnection{
		ctx:       ctx1,
		cancel:    cancel1,
		tokenHash: "session-one",
	}

	if !h.register(key, first) {
		t.Fatal("registration failed")
	}

	if !h.hasSession("room", "user", "session-one") {
		t.Fatal("active session missing")
	}

	if h.hasSession("room", "user", "wrong-session") {
		t.Fatal("different session accepted")
	}

	rows := []repository.RoomParticipant{
		{RoomID: "room", UserID: "user"},
		{RoomID: "other", UserID: "user"},
	}

	h.applyPresence(rows)

	if rows[0].ConnectionStatus != "CONNECTED" ||
		rows[1].ConnectionStatus != "DISCONNECTED" {
		t.Fatal("room presence isolation failed")
	}

	ctx2, cancel2 := context.WithCancel(root)
	defer cancel2()

	second := &liveConnection{
		ctx:       ctx2,
		cancel:    cancel2,
		tokenHash: "session-two",
	}

	if !h.register(key, second) {
		t.Fatal("replacement registration failed")
	}

	if ctx1.Err() == nil || h.isCurrent(key, first) {
		t.Fatal("stale connection remains active")
	}

	h.unregister(key, first)

	if !h.isCurrent(key, second) {
		t.Fatal("old disconnect removed new connection")
	}

	if h.hasSession("room", "user", "session-one") {
		t.Fatal("old session retained presence")
	}

	cancel2()

	if h.presenceStatus("room", "user") != "DISCONNECTED" {
		t.Fatal("cancelled connection still online")
	}

	h.unregister(key, second)
	h.Close()

	if h.register(key, second) {
		t.Fatal("registration accepted after shutdown")
	}
}
