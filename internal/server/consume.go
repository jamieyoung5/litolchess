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
		if err := protocol.Read(ctx, u.conn, &msg); err != nil {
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
		return u.challenge(ctx, msg)
	case protocol.ChallengeSettleMessageType:
		return u.challengeSettle(ctx, msg)
	case protocol.MoveMessageType:
		return u.move(ctx, msg)
	case protocol.ResignMessageType:
		return u.resign(ctx, msg)
	case protocol.DrawMessageType:
		return u.draw(ctx, msg)
	case protocol.TakebackMessageType:
		return u.takeback(ctx, msg)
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
