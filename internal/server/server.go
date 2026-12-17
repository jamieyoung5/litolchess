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
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "client certificate required", http.StatusUnauthorized)
			return
		}
		id := protocol.UserID(r.TLS.PeerCertificates[0])

		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()

		ctx := r.Context()

		// New connections from the same client supersede existing connections.
		if old, ok := store.Get(id); ok {
			_ = old.conn.Close(protocol.StatusNewUserConnection, "signed in from somewhere else")
			select {
			case <-old.done:
			case <-ctx.Done():
				return
			}
		}

		user := newUser(c, startPublisher(ctx, c), log, id)
		defer func() {
			store.RemoveIf(user.Info.ID, func(u *User) bool { return u == user })
			dropChallenges(user.Info.ID)
			dropGames(user.Info.ID)
			broadcastUsers()
			close(user.done)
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
