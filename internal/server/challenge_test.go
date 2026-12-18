package server

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/protocol"
)

func challenge(t *testing.T, from, to *tester, limit time.Duration) {
	t.Helper()

	msg := request(t, protocol.ChallengeMessageType, 1, protocol.ChallengeRequest{ID: to.Info.ID, Limit: limit})
	require.False(t, from.handle(context.Background(), msg))
}

func settle(t *testing.T, u *tester, with *tester, accepted bool) {
	t.Helper()

	msg := request(t, protocol.ChallengeSettleMessageType, 2, protocol.ChallengeSettleRequest{UserID: with.Info.ID, Accepted: accepted})
	require.False(t, u.handle(context.Background(), msg))
}

func TestChallenge(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	challenge(t, ann, bob, 3*time.Minute)

	reply := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 1)
	assert.Equal(t, protocol.ChallengeResponse{UserID: bob.Info.ID, Status: protocol.PendingChallengeStatus, Limit: 3 * time.Minute}, reply)

	notice := expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 0)
	assert.Equal(t, protocol.ChallengeResponse{UserID: ann.Info.ID, Status: protocol.PendingChallengeStatus, Limit: 3 * time.Minute}, notice)

	c, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	require.True(t, ok)
	assert.Equal(t, 3*time.Minute, c.Limit)
}

func TestChallengeTwiceTellsOnce(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	challenge(t, ann, bob, 0)
	challenge(t, ann, bob, 0)

	expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 1)
	reply := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 1)
	assert.Equal(t, protocol.PendingChallengeStatus, reply.Status)

	expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 0)
	bob.quiet(t)
}

func TestChallengeBothWays(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	challenge(t, ann, bob, 0)
	challenge(t, bob, ann, 0)

	_, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	assert.True(t, ok)
	_, ok = challenges.Edge(bob.Info.ID, ann.Info.ID)
	assert.True(t, ok)
}

func TestChallengeRefused(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")

	for _, tc := range []struct {
		name    string
		req     protocol.ChallengeRequest
		message string
	}{
		{"self", protocol.ChallengeRequest{ID: ann.Info.ID}, "cannot challenge yourself"},
		{"negative limit", protocol.ChallengeRequest{ID: uuid.New(), Limit: -time.Second}, "time limit out of range"},
		{"long limit", protocol.ChallengeRequest{ID: uuid.New(), Limit: maxLimit + time.Second}, "time limit out of range"},
	} {
		assert.False(t, ann.handle(context.Background(), request(t, protocol.ChallengeMessageType, 1, tc.req)), tc.name)
		expectError(t, ann, 1, protocol.InvalidPayload, tc.message)
	}
}

func TestChallengeMalformed(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")

	assert.False(t, ann.handle(context.Background(), malformed(protocol.ChallengeMessageType)))
	expectError(t, ann, 9, protocol.MalformedPayload, "")
}

func TestChallengeUnavailable(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	t.Run("not online", func(t *testing.T) {
		msg := request(t, protocol.ChallengeMessageType, 1, protocol.ChallengeRequest{ID: uuid.New()})
		ann.handle(context.Background(), msg)

		reply := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 1)
		assert.Equal(t, protocol.RejectedChallengeStatus, reply.Status)
		assert.Equal(t, protocol.RejectedUnavailable, reply.Context)
	})

	t.Run("already playing", func(t *testing.T) {
		startPlaying(t, ann, bob, 0)
		challenge(t, ann, bob, 0)

		reply := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 1)
		assert.Equal(t, protocol.RejectedUnavailable, reply.Context)
		bob.quiet(t)

		_, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
		assert.False(t, ok)
	})
}

func TestOpenChallengeNotifyFails(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	bob.User.queue = make(chan any)

	resp := ann.openChallenge(cancelled(), bob.Info.ID, 0)

	assert.Equal(t, protocol.RejectedUnavailable, resp.Context)
	_, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestAcceptChallenge(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 5*time.Minute)
	ann.next(t)
	bob.next(t)

	settle(t, bob, ann, true)

	reply := expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 2)
	notice := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 0)

	assert.Equal(t, protocol.AcceptedChallengeStatus, reply.Status)
	assert.Equal(t, ann.Info.ID, reply.UserID)
	assert.Equal(t, 5*time.Minute, reply.Limit)

	assert.Equal(t, protocol.AcceptedChallengeStatus, notice.Status)
	assert.Equal(t, bob.Info.ID, notice.UserID)
	assert.Equal(t, 5*time.Minute, notice.Limit)

	assert.ElementsMatch(t, []string{"white", "black"}, []string{reply.Side, notice.Side})

	g, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	require.True(t, ok)
	t.Cleanup(func() { g.finish() })

	side, _ := g.side(bob.User)
	assert.Equal(t, reply.Side, side.String())

	_, ok = challenges.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestRejectChallenge(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 0)
	ann.next(t)
	bob.next(t)

	settle(t, bob, ann, false)

	reply := expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 2)
	assert.Equal(t, protocol.ChallengeResponse{UserID: ann.Info.ID, Status: protocol.RejectedChallengeStatus, Context: protocol.RejectedUser}, reply)

	notice := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 0)
	assert.Equal(t, protocol.ChallengeResponse{UserID: bob.Info.ID, Status: protocol.RejectedChallengeStatus, Context: protocol.RejectedUser}, notice)

	_, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
	_, ok = games.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestWithdrawChallenge(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 0)
	ann.next(t)
	bob.next(t)

	settle(t, ann, bob, false)

	reply := expect[protocol.ChallengeResponse](t, ann, protocol.ChallengeMessageType, 2)
	assert.Equal(t, protocol.RejectedChallengeStatus, reply.Status)

	notice := expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 0)
	assert.Equal(t, ann.Info.ID, notice.UserID)
	assert.Equal(t, protocol.RejectedUser, notice.Context)

	_, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestCannotAcceptOwnChallenge(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 0)
	ann.next(t)
	bob.next(t)

	settle(t, ann, bob, true)

	expectError(t, ann, 2, protocol.InvalidPayload, "no challenge with that user")
	_, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	assert.True(t, ok)
}

func TestSettleOnlyOnce(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 0)
	ann.next(t)
	bob.next(t)

	settle(t, bob, ann, false)
	bob.next(t)
	ann.next(t)

	settle(t, bob, ann, true)
	expectError(t, bob, 2, protocol.InvalidPayload, "no challenge with that user")
}

func TestSettleMalformed(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")

	assert.False(t, ann.handle(context.Background(), malformed(protocol.ChallengeSettleMessageType)))
	expectError(t, ann, 9, protocol.MalformedPayload, "")
}

func TestSettleWhileChallengerAway(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 0)
	ann.next(t)
	bob.next(t)
	store.Remove(ann.Info.ID)
	gone(ann.Info.ID)

	settle(t, bob, ann, true)

	reply := expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 2)
	assert.Equal(t, protocol.AcceptedChallengeStatus, reply.Status)
	g, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	require.True(t, ok, "waiting for ann to come back")
	t.Cleanup(func() { g.finish() })
	assert.Equal(t, "ann", g.opponent(bob.Info.ID).Name)
}

func TestRejectWhileChallengerAway(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 0)
	ann.next(t)
	bob.next(t)
	store.Remove(ann.Info.ID)

	settle(t, bob, ann, false)

	reply := expect[protocol.ChallengeResponse](t, bob, protocol.ChallengeMessageType, 2)
	assert.Equal(t, protocol.RejectedUser, reply.Context)
	assert.Zero(t, edges(challenges.All()))
}

func TestChallengeKeepsNames(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	challenge(t, ann, bob, 3*time.Minute)

	c, ok := challenges.Edge(ann.Info.ID, bob.Info.ID)
	require.True(t, ok)
	assert.Equal(t, &Challenge{From: ann.Info, To: bob.Info, Limit: 3 * time.Minute}, c)
}

func TestStartGameAlreadyPlaying(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	existing := startPlaying(t, ann, bob, 0)

	resp := bob.startGame(context.Background(), ann.Info, 0)

	assert.Equal(t, protocol.RejectedUnavailable, resp.Context)
	g, _ := games.Edge(ann.Info.ID, bob.Info.ID)
	assert.Same(t, existing, g)
	ann.quiet(t)
}

func TestStartGameOtherLeft(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	store.Remove(ann.Info.ID)

	resp := bob.startGame(context.Background(), ann.Info, 0)

	assert.Equal(t, protocol.RejectedUnavailable, resp.Context)
	_, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestStartGameOtherAway(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	store.Remove(ann.Info.ID)
	gone(ann.Info.ID)

	resp := bob.startGame(context.Background(), ann.Info, 0)

	assert.Equal(t, protocol.AcceptedChallengeStatus, resp.Status)
	g, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	require.True(t, ok)
	g.finish()
}

func TestStartGameNotifyFails(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	ann.User.queue = make(chan any)

	resp := bob.startGame(cancelled(), ann.Info, 0)

	assert.Equal(t, protocol.RejectedUnavailable, resp.Context)
	_, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestStartGamePicksBothColours(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	seen := map[string]bool{}
	for range 64 {
		resp := bob.startGame(context.Background(), ann.Info, 0)
		seen[resp.Side] = true

		g, _ := games.Edge(ann.Info.ID, bob.Info.ID)
		g.finish()
		ann.next(t)
	}

	assert.True(t, seen["white"])
	assert.True(t, seen["black"])
}

func TestDropChallenges(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	cat := newTester(t, "cat")
	dan := newTester(t, "dan")
	challenge(t, ann, bob, 0)
	challenge(t, cat, ann, 0)
	challenge(t, cat, dan, 0)
	for _, u := range []*tester{ann, bob, cat, cat, ann, dan} {
		u.next(t)
	}

	dropChallenges(ann.Info.ID)

	for _, u := range []*tester{bob, cat} {
		notice := expect[protocol.ChallengeResponse](t, u, protocol.ChallengeMessageType, 0)
		assert.Equal(t, protocol.ChallengeResponse{UserID: ann.Info.ID, Status: protocol.RejectedChallengeStatus, Context: protocol.RejectedUnavailable}, notice)
	}
	dan.quiet(t)
	ann.quiet(t)

	assert.Empty(t, challengesOf(ann.Info.ID))
	_, ok := challenges.Edge(cat.Info.ID, dan.Info.ID)
	assert.True(t, ok)
}

func TestDropChallengesSkipsGoneAndFull(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")
	cat := newTester(t, "cat")
	challenge(t, ann, bob, 0)
	challenge(t, ann, cat, 0)
	store.Remove(bob.Info.ID)
	cat.User.queue = make(chan any)

	dropChallenges(ann.Info.ID)

	assert.Empty(t, challengesOf(ann.Info.ID))
}

func TestTell(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")

	require.NoError(t, ann.tell(context.Background(), protocol.DrawMessageType, protocol.Draw{UserID: ann.Info.ID}))

	d := expect[protocol.Draw](t, ann, protocol.DrawMessageType, 0)
	assert.Equal(t, ann.Info.ID, d.UserID)
}

func TestTellUnmarshalable(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")

	assert.Error(t, ann.tell(context.Background(), protocol.DrawMessageType, make(chan int)))
	ann.quiet(t)
}
