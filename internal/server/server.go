package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/coder/websocket"
	"go.uber.org/zap"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

func Route(log *zap.Logger) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", handleConn(log))

	return mux
}

// handleConn runs one client connection from accept to close.
func handleConn(log *zap.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()

		ctx := r.Context()
		user := newUser(c, startPublisher(ctx, c), log)
		defer func() {
			store.Remove(user.Info.ID)
			dropChallenges(user.Info.ID)
			dropGames(user.Info.ID)
			broadcastUsers()
		}()

		if err := register(ctx, user); err != nil {
			code := protocol.StatusInvalidRegistration
			if errors.Is(err, context.DeadlineExceeded) {
				code = protocol.StatusRegistrationTimeout
			}

			_ = c.Close(code, err.Error())
			return
		}

		user.log = log.With(zap.String("id", user.Info.ID.String()), zap.String("name", user.Info.Name))
		user.log.Info("user registered")
		broadcastUsers()

		user.consume(ctx)
	}
}
