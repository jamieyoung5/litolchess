package server

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"uuid"

	"github.com/jamieyoung5/gostrc"

	"github.com/jamieyoung5/littolchess/internal/protocol"
)

// challenges is a directional graph where nodes are user ids, and edges are challenges
var challenges = gostrc.NewDiGraph[uuid.UUID, *Challenge]()

type Challenge struct{}

func (u *User) challenge(ctx context.Context, msg protocol.Envelope) bool {
	var req protocol.ChallengeRequest
	if err := json.Unmarshal(msg.Payload, &req); err != nil {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.MalformedPayload,
			Message: err.Error(),
		})
	}

	if req.ID == u.Info.ID {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.InvalidPayload,
			Message: "cannot challenge yourself",
		})
	}

	return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, u.openChallenge(ctx, req.ID))
}

// openChallenge adds a challenge from u to the recipient and tells the recipient about it.
func (u *User) openChallenge(ctx context.Context, to uuid.UUID) protocol.ChallengeResponse {
	unavailable := protocol.ChallengeResponse{
		UserID:  to,
		Status:  protocol.RejectedChallengeStatus,
		Context: protocol.RejectedUnavailable,
	}
	pending := protocol.ChallengeResponse{UserID: to, Status: protocol.PendingChallengeStatus}

	recipient, ok := store.Get(to)
	if !ok {
		return unavailable
	}

	if !challenges.AddEdge(u.Info.ID, to, &Challenge{}) {
		// already pending
		return pending
	}

	notice, err := envelope(protocol.ChallengeMessageType, 0, protocol.ChallengeResponse{
		UserID: u.Info.ID,
		Status: protocol.PendingChallengeStatus,
	})
	if err == nil {
		err = recipient.send(ctx, notice)
	}
	if err != nil {
		challenges.RemoveEdge(u.Info.ID, to)
		return unavailable
	}

	return pending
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
