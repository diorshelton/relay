package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func main() {
	game := NewGameState()
	hub := NewHub(game)

	mux := http.NewServeMux()

	//WebSocket endpoint
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "./index.html")
	})

	mux.HandleFunc("GET /ws", wsHandler(hub, 20*time.Second, 10*time.Second))

	portStr := os.Getenv("PORT")
	if portStr == "" {
		portStr = "8080"
	}

	addr := ":" + portStr

	fmt.Printf("Starting server on port %s\n", portStr)

	err := http.ListenAndServe(addr, mux)
	if err != nil {
		log.Fatalf("Server failed to start %v", err)
	}
}

func wsHandler(hub *Hub, interval, timeout time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			log.Printf("Handshake failed: %v\n", err)
			return
		}

		log.Println("WebSocket connection established successfully")

		player, err := hub.Join(c)
		if err != nil {
			// Join never added c to the hub, so there's nothing to tear down —
			// just reject this connection.
			c.Close(websocket.StatusPolicyViolation, "game already full")
			return
		}

		defer hub.EndGame(c)
		hub.broadcastState()

		// Ping needs a concurrent reader to process pongs. On a missed pong,
		// cancel that read so every disconnect takes the same cleanup path.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			defer cancel()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					pingCtx, stop := context.WithTimeout(ctx, timeout)
					err := c.Ping(pingCtx)
					stop()
					if err != nil {
						if ctx.Err() == nil {
							log.Printf("Heartbeat failed: %v", err)
						}
						return
					}
				}
			}
		}()

		var msg MoveMessage

		for {
			err := wsjson.Read(ctx, c, &msg)
			if err != nil {
				log.Printf("Read error: %v", err)
				break
			}

			err = hub.applyMove(player, msg.Position)
			if err != nil {
				log.Printf("Move err: %v", err)
				if sendErr := hub.sendError(c, err); sendErr != nil {
					log.Printf("Failed writing to connection: %v", sendErr)
				}
			} else {
				hub.broadcastState()
			}
		}
	}
}
