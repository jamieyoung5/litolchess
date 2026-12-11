package server

import (
	"context"
	"encoding/json"
	"maps"
	"math/rand/v2"
	"slices"
	"time"
	"uuid"

	"github.com/jamieyoung5/gostrc"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// challenges is a directional graph where nodes are user ids, and edges are challenges
var challenges = gostrc.NewDiGraph[uuid.UUID, *Challenge]()

// maxLimit is the longest clock a challenge can ask for.
const maxLimit = 3 * time.Hour

type Challenge struct {
	// Limit is each side's time, zero for an untimed game.
	Limit time.Duration
}

// challengeSettle answers a challenge. The recipient accepts or rejects it,
// and the challenger can reject their own to withdraw it.
func (u *User) challengeSettle(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.ChallengeSettleRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.MalformedPayload,
			Message: err.Error(),
		})
	}

	// Removing the challenge claims it, so only one answer ever gets through.
	c, ok := challenges.RemoveEdge(req.UserID, u.Info.ID)
	if !ok && !req.Accepted {
		_, ok = challenges.RemoveEdge(u.Info.ID, req.UserID)
	}
	if !ok {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.InvalidPayload,
			Message: "no challenge with that user",
		})
	}

	other, ok := store.Get(req.UserID)
	if !ok {
		return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, protocol.ChallengeResponse{
			UserID:  req.UserID,
			Status:  protocol.RejectedChallengeStatus,
			Context: protocol.RejectedUnavailable,
		})
	}

	if !req.Accepted {
		_ = other.notify(ctx, protocol.ChallengeResponse{
			UserID:  u.Info.ID,
			Status:  protocol.RejectedChallengeStatus,
			Context: protocol.RejectedUser,
		})

		return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, protocol.ChallengeResponse{
			UserID:  other.Info.ID,
			Status:  protocol.RejectedChallengeStatus,
			Context: protocol.RejectedUser,
		})
	}

	return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, u.startGame(ctx, other, c.Limit))
}

// startGame starts a game between u and the user whose challenge they
// accepted, and returns what to tell u.
func (u *User) startGame(ctx context.Context, other *User, limit time.Duration) protocol.ChallengeResponse {
	unavailable := protocol.ChallengeResponse{
		UserID:  other.Info.ID,
		Status:  protocol.RejectedChallengeStatus,
		Context: protocol.RejectedUnavailable,
	}

	white, black := u, other
	if rand.IntN(2) == 0 {
		white, black = other, u
	}

	game := newGame(white, black, limit)
	if !games.AddEdge(u.Info.ID, other.Info.ID, game) {
		// already playing each other
		game.finish()
		return unavailable
	}

	// They may have left since, after their games were ended.
	if _, ok := store.Get(other.Info.ID); !ok {
		games.RemoveEdge(u.Info.ID, other.Info.ID)
		game.finish()
		return unavailable
	}

	otherSide, _ := game.side(other)
	err := other.notify(ctx, protocol.ChallengeResponse{
		UserID: u.Info.ID,
		Status: protocol.AcceptedChallengeStatus,
		Side:   otherSide.String(),
		Limit:  limit,
	})
	if err != nil {
		games.RemoveEdge(u.Info.ID, other.Info.ID)
		game.finish()
		return unavailable
	}

	side, _ := game.side(u)
	return protocol.ChallengeResponse{
		UserID: other.Info.ID,
		Status: protocol.AcceptedChallengeStatus,
		Side:   side.String(),
		Limit:  limit,
	}
}

func (u *User) challenge(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.ChallengeRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.MalformedPayload,
			Message: err.Error(),
		})
	}

	if req.ID == u.Info.ID {
		return u.refuse(ctx, msg.ID, protocol.InvalidPayload, "cannot challenge yourself")
	}

	if req.Limit < 0 || req.Limit > maxLimit {
		return u.refuse(ctx, msg.ID, protocol.InvalidPayload, "time limit out of range")
	}

	return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, u.openChallenge(ctx, req.ID, req.Limit))
}

// openChallenge adds a challenge from u to the recipient and tells the recipient about it.
func (u *User) openChallenge(ctx context.Context, to uuid.UUID, limit time.Duration) protocol.ChallengeResponse {
	unavailable := protocol.ChallengeResponse{
		UserID:  to,
		Status:  protocol.RejectedChallengeStatus,
		Context: protocol.RejectedUnavailable,
	}
	pending := protocol.ChallengeResponse{UserID: to, Status: protocol.PendingChallengeStatus, Limit: limit}

	recipient, ok := store.Get(to)
	if !ok {
		return unavailable
	}

	if _, playing := games.Edge(u.Info.ID, to); playing {
		return unavailable
	}

	if !challenges.AddEdge(u.Info.ID, to, &Challenge{Limit: limit}) {
		// already pending
		return pending
	}

	// They may have left since, after their challenges were cleared.
	if _, ok := store.Get(to); !ok {
		challenges.RemoveEdge(u.Info.ID, to)
		return unavailable
	}

	err := recipient.notify(ctx, protocol.ChallengeResponse{
		UserID: u.Info.ID,
		Status: protocol.PendingChallengeStatus,
		Limit:  limit,
	})
	if err != nil {
		challenges.RemoveEdge(u.Info.ID, to)
		return unavailable
	}

	return pending
}

// notify tells the user about a challenge they didn't ask about.
func (u *User) notify(ctx context.Context, resp protocol.ChallengeResponse) error {
	return u.tell(ctx, protocol.ChallengeMessageType, resp)
}

// tell sends the user something they didn't ask for.
func (u *User) tell(ctx context.Context, t protocol.MessageType, v any) error {
	msg, err := envelope(t, 0, v)
	if err != nil {
		return err
	}

	return u.send(ctx, msg)
}

// dropChallenges removes every challenge to or from the user and tells the other users.
func dropChallenges(id uuid.UUID) {
	others := slices.Concat(
		slices.Collect(maps.Keys(challenges.Out(id))),
		slices.Collect(maps.Keys(challenges.In(id))),
	)
	challenges.RemoveNode(id)

	msg, err := envelope(protocol.ChallengeMessageType, 0, protocol.ChallengeResponse{
		UserID:  id,
		Status:  protocol.RejectedChallengeStatus,
		Context: protocol.RejectedUnavailable,
	})
	if err != nil {
		return
	}

	for _, other := range others {
		u, ok := store.Get(other)
		if !ok {
			continue
		}

		select {
		case u.queue <- msg:
		default:
			// queue is full, drop the notice
		}
	}
}
