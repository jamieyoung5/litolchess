package server

import (
	"context"

	"github.com/coder/websocket"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// consume handles the user's messages until the connection ends.
func (u *User) consume(ctx context.Context) {
	for {
		var msg protocol.Envelope
		if err := read(ctx, u.conn, &msg); err != nil {
			// the client hung up without deregistering
			if websocket.CloseStatus(err) != -1 {
				u.log.Info("user disconnected")
				return
			}

			_ = u.conn.Close(protocol.StatusInvalidMessage, "malformed message")
			return
		}

		if done := u.handle(ctx, msg); done {
			return
		}
	}
}

// handle acts on one message and reports whether the connection is done.
func (u *User) handle(ctx context.Context, msg protocol.Envelope) bool {
	switch msg.Type {
	case protocol.DeregisterMessageType:
		return u.deregister()
	case protocol.ChallengeMessageType:
		return u.challenge(ctx)
	default:
		return true
	}
}

func (u *User) deregister() bool {
	store.Remove(u.Info.ID)
	u.log.Info("user deregistered")
	_ = u.conn.Close(websocket.StatusNormalClosure, "client de-registered")

	return true
}

func (u *User) challenge(ctx context.Context) bool {
	// TODO: handle challenges
	if err := u.send(ctx, protocol.Envelope{}); err != nil {
		_ = u.conn.Close(protocol.StatusResponseTimeout, err.Error())
		return true
	}

	return false
}
