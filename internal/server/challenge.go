package server

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"math/rand/v2"
	"slices"
	"time"
	"uuid"

	"github.com/jamieyoung5/gostrc"

	"github.com/jamieyoung5/litolchess/protocol"
)

// challenges is a directional graph where nodes are user ids, and edges are
// challenges waiting for an answer. A challenge lasts until it's answered,
// whether or not its players are connected.
var challenges = gostrc.NewDiGraph[uuid.UUID, *Challenge]()

// maxLimit is the longest clock a challenge can ask for.
const maxLimit = 3 * time.Hour

// Challenge is never changed once made.
type Challenge struct {
	From, To protocol.UserInfo
	// Limit is each side's time, zero for an untimed game.
	Limit time.Duration
}

// other is the player in the challenge who isn't id.
func (c *Challenge) other(id uuid.UUID) protocol.UserInfo {
	if c.From.ID == id {
		return c.To
	}

	return c.From
}

// challengesOf are the challenges to and from the user with id, by the other
// player's name.
func challengesOf(id uuid.UUID) []*Challenge {
	theirs := slices.Concat(
		slices.Collect(maps.Values(challenges.Out(id))),
		slices.Collect(maps.Values(challenges.In(id))),
	)
	slices.SortFunc(theirs, func(a, b *Challenge) int {
		return cmp.Compare(a.other(id).Name, b.other(id).Name)
	})

	return theirs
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
		c, ok = challenges.RemoveEdge(u.Info.ID, req.UserID)
	}
	if !ok {
		return u.reply(ctx, protocol.ErrorMessageType, msg.ID, protocol.Error{
			Type:    protocol.InvalidPayload,
			Message: "no challenge with that user",
		})
	}

	other := c.other(u.Info.ID)
	if !req.Accepted {
		tellPlayer(ctx, other.ID, protocol.ChallengeMessageType, protocol.ChallengeResponse{
			UserID:  u.Info.ID,
			Status:  protocol.RejectedChallengeStatus,
			Context: protocol.RejectedUser,
		})

		return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, protocol.ChallengeResponse{
			UserID:  other.ID,
			Status:  protocol.RejectedChallengeStatus,
			Context: protocol.RejectedUser,
		})
	}

	return u.reply(ctx, protocol.ChallengeMessageType, msg.ID, u.startGame(ctx, other, c.Limit))
}

// startGame starts a game between u and the user whose challenge they
// accepted, and returns what to tell u. The challenger may be away, and finds
// the game when they come back.
func (u *User) startGame(ctx context.Context, other protocol.UserInfo, limit time.Duration) protocol.ChallengeResponse {
	unavailable := protocol.ChallengeResponse{
		UserID:  other.ID,
		Status:  protocol.RejectedChallengeStatus,
		Context: protocol.RejectedUnavailable,
	}

	white, black := u.Info, other
	if rand.IntN(2) == 0 {
		white, black = other, u.Info
	}

	game := newGame(white, black, limit)
	if !game.add() {
		// already playing each other
		return unavailable
	}

	otherSide, _ := game.sideOf(other.ID)
	accepted := protocol.ChallengeResponse{
		UserID: u.Info.ID,
		Status: protocol.AcceptedChallengeStatus,
		Side:   otherSide.String(),
		Limit:  limit,
	}

	if challenger, ok := store.Get(other.ID); ok {
		if err := challenger.notify(ctx, accepted); err != nil {
			game.finish()
			return unavailable
		}
	} else if !isAway(other.ID) {
		// They didn't come back in time, so their games have been ended.
		game.finish()
		return unavailable
	}

	side, _ := game.side(u)
	return protocol.ChallengeResponse{
		UserID: other.ID,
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

	if !challenges.AddEdge(u.Info.ID, to, &Challenge{From: u.Info, To: recipient.Info, Limit: limit}) {
		// already pending
		return pending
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

// dropChallenges removes every challenge to or from the user and tells the
// other users.
func dropChallenges(id uuid.UUID) {
	msg, err := envelope(protocol.ChallengeMessageType, 0, protocol.ChallengeResponse{
		UserID:  id,
		Status:  protocol.RejectedChallengeStatus,
		Context: protocol.RejectedUnavailable,
	})
	if err != nil {
		return
	}

	var others []uuid.UUID
	for to := range challenges.Out(id) {
		if _, ok := challenges.RemoveEdge(id, to); ok {
			others = append(others, to)
		}
	}
	for from := range challenges.In(id) {
		if _, ok := challenges.RemoveEdge(from, id); ok {
			others = append(others, from)
		}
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
