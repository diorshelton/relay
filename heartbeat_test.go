package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestSilentPeerEndsGame(t *testing.T) {
	hub := NewHub(NewGameState())
	server := httptest.NewServer(wsHandler(hub, 50*time.Millisecond, 500*time.Millisecond))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()

	join := func(opts *websocket.DialOptions) *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.CloseNow() })
		var state GameState
		if err := wsjson.Read(ctx, c, &state); err != nil {
			t.Fatal(err)
		}
		return c
	}

	survivor := join(nil)
	// Stay idle but responsive for two pings. Then stop answering without
	// sending a close frame, as a silent intermediary might do.
	var pings atomic.Int32
	silent := join(&websocket.DialOptions{
		OnPingReceived: func(context.Context, []byte) bool {
			return pings.Add(1) < 3
		},
	})
	silent.CloseRead(ctx)
	var state GameState
	if err := wsjson.Read(ctx, survivor, &state); err != nil {
		t.Fatal(err) // second player joined
	}
	_, _, err := survivor.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusNormalClosure || pings.Load() < 3 {
		t.Fatalf("after %d pings, expected a normal close, got %v", pings.Load(), err)
	}

	// The surviving browser's Play again button opens a new connection.
	next := join(nil)
	if err := wsjson.Write(ctx, next, MoveMessage{Position: 4}); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Read(ctx, next, &state); err != nil || state.Board[4] != "X" {
		t.Fatalf("new round: state = %+v, err = %v", state, err)
	}
}
