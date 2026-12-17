package server

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
	"github.com/jamieyoung5/litolchess/protocol"
)

// pair is a game between ann, white, and bob, black.
func pair(t *testing.T, limit time.Duration) (*tester, *tester, *Game) {
	t.Helper()

	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	return ann, bob, startPlaying(t, ann, bob, limit)
}

func mustPlay(t *testing.T, g *Game, u *tester, m chess.Move) turn {
	t.Helper()

	tn, err := g.play(u.User, m)
	require.NoError(t, err)
	require.True(t, tn.played)

	return tn
}

func TestNewGame(t *testing.T) {
	reset(t)
	ann := newTester(t, "ann")
	bob := newTester(t, "bob")

	untimed := newGame(ann.User, bob.User, 0)
	defer untimed.finish()
	assert.Nil(t, untimed.timer)
	assert.Nil(t, untimed.clock())
	assert.Equal(t, chess.White, untimed.pos.Turn())

	timed := newGame(ann.User, bob.User, time.Minute)
	defer timed.finish()
	assert.NotNil(t, timed.timer)
	assert.Equal(t, &protocol.Clock{White: time.Minute, Black: time.Minute}, timed.clock())
}

func TestSideAndOpponent(t *testing.T) {
	ann, bob, g := pair(t, 0)
	cat := newTester(t, "cat")

	side, ok := g.side(ann.User)
	assert.True(t, ok)
	assert.Equal(t, chess.White, side)

	side, ok = g.side(bob.User)
	assert.True(t, ok)
	assert.Equal(t, chess.Black, side)

	_, ok = g.side(cat.User)
	assert.False(t, ok)

	assert.Same(t, bob.User, g.opponent(ann.User))
	assert.Same(t, ann.User, g.opponent(bob.User))
}

func TestPlay(t *testing.T) {
	ann, bob, g := pair(t, 0)

	tn := mustPlay(t, g, ann, mv("e2", "e4"))
	assert.Empty(t, tn.reason)
	assert.Equal(t, chess.Black, g.pos.Turn())
	assert.Len(t, g.history, 1)

	mustPlay(t, g, bob, mv("e7", "e5"))
	assert.Equal(t, chess.White, g.pos.Turn())
}

func TestPlayRefused(t *testing.T) {
	ann, bob, g := pair(t, 0)
	cat := newTester(t, "cat")

	_, err := g.play(cat.User, mv("e2", "e4"))
	assert.ErrorIs(t, err, errNotPlaying)

	_, err = g.play(bob.User, mv("e7", "e5"))
	assert.ErrorIs(t, err, errNotYourTurn)

	_, err = g.play(ann.User, mv("e2", "e5"))
	assert.ErrorIs(t, err, errIllegalMove)

	g.finish()
	_, err = g.play(ann.User, mv("e2", "e4"))
	assert.ErrorIs(t, err, errGameOver)
}

func TestPlayToMate(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("f2", "f3"))
	mustPlay(t, g, bob, mv("e7", "e5"))
	mustPlay(t, g, ann, mv("g2", "g4"))

	tn := mustPlay(t, g, bob, mv("d8", "h4"))

	assert.Equal(t, "checkmate", tn.reason)
	assert.Equal(t, chess.Black, tn.winner)

	_, err := g.play(ann.User, mv("e2", "e4"))
	assert.ErrorIs(t, err, errGameOver)
}

func TestPlayOutOfTime(t *testing.T) {
	ann, _, g := pair(t, time.Hour)
	g.whiteLeft = time.Millisecond
	g.since = time.Now().Add(-time.Second)

	tn, err := g.play(ann.User, mv("e2", "e4"))

	require.NoError(t, err)
	assert.False(t, tn.played)
	assert.Equal(t, "white ran out of time", tn.reason)
	assert.Equal(t, chess.Black, tn.winner)
	assert.Equal(t, chess.White, g.pos.Turn())
}

func TestPlaySpendsTime(t *testing.T) {
	ann, _, g := pair(t, time.Hour)
	g.since = time.Now().Add(-time.Minute)

	mustPlay(t, g, ann, mv("e2", "e4"))

	assert.InDelta(t, 59*time.Minute, g.whiteLeft, float64(time.Second))
	assert.Equal(t, time.Hour, g.blackLeft)
}

func TestMoveDeclinesDraw(t *testing.T) {
	ann, bob, g := pair(t, 0)

	_, err := g.draw(ann.User)
	require.NoError(t, err)
	mustPlay(t, g, ann, mv("e2", "e4"))
	assert.Equal(t, chess.White, g.offer, "the offer stands through the offerer's own move")

	mustPlay(t, g, bob, mv("e7", "e5"))
	assert.Zero(t, g.offer, "the side asked moved instead")
}

func TestMoveClearsTakeback(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("e2", "e4"))

	_, err := g.takeBack(ann.User)
	require.NoError(t, err)
	require.Equal(t, chess.White, g.takeback)

	mustPlay(t, g, bob, mv("e7", "e5"))
	assert.Zero(t, g.takeback)
}

func TestDraw(t *testing.T) {
	ann, bob, g := pair(t, 0)

	agreed, err := g.draw(ann.User)
	require.NoError(t, err)
	assert.False(t, agreed)

	agreed, err = g.draw(ann.User)
	require.NoError(t, err)
	assert.False(t, agreed, "asking twice isn't agreeing")

	agreed, err = g.draw(bob.User)
	require.NoError(t, err)
	assert.True(t, agreed)
}

func TestDrawRefused(t *testing.T) {
	_, _, g := pair(t, 0)
	cat := newTester(t, "cat")

	_, err := g.draw(cat.User)
	assert.ErrorIs(t, err, errNotPlaying)
}

func TestTakeBackOwnMove(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("e2", "e4"))

	n, err := g.takeBack(ann.User)
	require.NoError(t, err)
	assert.Zero(t, n)

	n, err = g.takeBack(bob.User)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	assert.Equal(t, chess.White, g.pos.Turn())
	assert.Equal(t, byte('P'), g.pos.Piece(sq("e2")))
	assert.Empty(t, g.history)
	assert.Zero(t, g.takeback)
}

func TestTakeBackPastReply(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("e2", "e4"))
	mustPlay(t, g, bob, mv("e7", "e5"))

	_, err := g.takeBack(ann.User)
	require.NoError(t, err)
	n, err := g.takeBack(bob.User)
	require.NoError(t, err)

	assert.Equal(t, 2, n)
	assert.Equal(t, chess.White, g.pos.Turn())
	assert.Equal(t, byte('P'), g.pos.Piece(sq("e2")))
	assert.Equal(t, byte('p'), g.pos.Piece(sq("e7")))
}

func TestTakeBackNothing(t *testing.T) {
	ann, bob, g := pair(t, 0)

	_, err := g.takeBack(ann.User)
	assert.ErrorIs(t, err, errNoTakeback)

	mustPlay(t, g, ann, mv("e2", "e4"))
	_, err = g.takeBack(bob.User)
	assert.ErrorIs(t, err, errNoTakeback, "black hasn't moved")
}

func TestTakeBackClearsDraw(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("e2", "e4"))
	_, err := g.draw(ann.User)
	require.NoError(t, err)

	_, err = g.takeBack(ann.User)
	require.NoError(t, err)
	_, err = g.takeBack(bob.User)
	require.NoError(t, err)

	assert.Zero(t, g.offer)
}

func TestTakeBackKeepsTimeSpent(t *testing.T) {
	ann, bob, g := pair(t, time.Hour)
	mustPlay(t, g, ann, mv("e2", "e4"))
	_, err := g.takeBack(ann.User)
	require.NoError(t, err)
	g.since = time.Now().Add(-time.Minute)

	_, err = g.takeBack(bob.User)
	require.NoError(t, err)

	assert.InDelta(t, 59*time.Minute, g.blackLeft, float64(time.Second))
}

func TestUndoes(t *testing.T) {
	ann, bob, g := pair(t, 0)
	assert.Zero(t, g.undoes(chess.White))
	assert.Zero(t, g.undoes(chess.Black))

	mustPlay(t, g, ann, mv("e2", "e4"))
	assert.Equal(t, 1, g.undoes(chess.White))
	assert.Zero(t, g.undoes(chess.Black))

	mustPlay(t, g, bob, mv("e7", "e5"))
	assert.Equal(t, 2, g.undoes(chess.White))
	assert.Equal(t, 1, g.undoes(chess.Black))
}

func TestSpend(t *testing.T) {
	_, _, untimed := pair(t, 0)
	untimed.since = time.Now().Add(-time.Hour)
	assert.True(t, untimed.spend(chess.White))

	_, _, g := pair(t, time.Minute)
	g.since = time.Now().Add(-10 * time.Second)
	assert.True(t, g.spend(chess.Black))
	assert.InDelta(t, 50*time.Second, g.blackLeft, float64(time.Second))
	assert.Equal(t, time.Minute, g.whiteLeft)

	g.since = time.Now().Add(-time.Hour)
	assert.False(t, g.spend(chess.Black))
	assert.Zero(t, g.blackLeft)
}

func TestFlagEndsGame(t *testing.T) {
	ann, bob, g := pair(t, 50*time.Millisecond)

	for _, u := range []*tester{ann, bob} {
		over := expect[protocol.GameOver](t, u, protocol.GameOverMessageType, 0)
		assert.Equal(t, "white ran out of time", over.Reason)
		assert.Equal(t, "black", over.Winner)
	}

	_, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
	assert.True(t, g.ended)
}

func TestFlagEarlyRearms(t *testing.T) {
	ann, bob, g := pair(t, time.Hour)

	g.flag()

	ann.quiet(t)
	bob.quiet(t)
	assert.False(t, g.ended)
}

func TestFlagAfterEnd(t *testing.T) {
	ann, bob, g := pair(t, time.Hour)
	g.finish()
	g.blackLeft, g.whiteLeft = 0, 0

	g.flag()

	ann.quiet(t)
	bob.quiet(t)
}

func TestFinish(t *testing.T) {
	_, _, g := pair(t, time.Hour)

	g.finish()

	assert.True(t, g.ended)
	assert.False(t, g.timer.Stop(), "already stopped")
}

func TestMoveHandler(t *testing.T) {
	ann, bob, _ := pair(t, 0)

	msg := request(t, protocol.MoveMessageType, 5, protocol.Move{UserID: bob.Info.ID, Move: protocol.Ply(mv("e2", "e4"))})
	assert.False(t, ann.handle(context.Background(), msg))

	notice := expect[protocol.Move](t, bob, protocol.MoveMessageType, 0)
	assert.Equal(t, protocol.Move{UserID: ann.Info.ID, Move: protocol.Ply(mv("e2", "e4"))}, notice)

	reply := expect[protocol.Move](t, ann, protocol.MoveMessageType, 5)
	assert.Equal(t, protocol.Move{UserID: bob.Info.ID, Move: protocol.Ply(mv("e2", "e4"))}, reply)
}

func TestMoveHandlerSendsClock(t *testing.T) {
	ann, bob, _ := pair(t, time.Minute)

	msg := request(t, protocol.MoveMessageType, 5, protocol.Move{UserID: bob.Info.ID, Move: protocol.Ply(mv("e2", "e4"))})
	ann.handle(context.Background(), msg)

	notice := expect[protocol.Move](t, bob, protocol.MoveMessageType, 0)
	require.NotNil(t, notice.Clock)
	assert.Equal(t, time.Minute, notice.Clock.Black)
	assert.LessOrEqual(t, notice.Clock.White, time.Minute)

	reply := expect[protocol.Move](t, ann, protocol.MoveMessageType, 5)
	assert.Equal(t, notice.Clock, reply.Clock)
}

func TestMoveHandlerRefused(t *testing.T) {
	ann, bob, _ := pair(t, 0)
	cat := newTester(t, "cat")

	ann.handle(context.Background(), request(t, protocol.MoveMessageType, 5, protocol.Move{UserID: bob.Info.ID, Move: protocol.Ply(mv("e2", "e5"))}))
	expectError(t, ann, 5, protocol.InvalidPayload, "illegal move")

	ann.handle(context.Background(), request(t, protocol.MoveMessageType, 6, protocol.Move{UserID: cat.Info.ID, Move: protocol.Ply(mv("e2", "e4"))}))
	expectError(t, ann, 6, protocol.InvalidPayload, "no game with that user")

	ann.handle(context.Background(), malformed(protocol.MoveMessageType))
	expectError(t, ann, 9, protocol.MalformedPayload, "")

	bob.quiet(t)
}

func TestMoveHandlerEndsGame(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("f2", "f3"))
	mustPlay(t, g, bob, mv("e7", "e5"))
	mustPlay(t, g, ann, mv("g2", "g4"))

	bob.handle(context.Background(), request(t, protocol.MoveMessageType, 5, protocol.Move{UserID: ann.Info.ID, Move: protocol.Ply(mv("d8", "h4"))}))

	expect[protocol.Move](t, ann, protocol.MoveMessageType, 0)
	expect[protocol.Move](t, bob, protocol.MoveMessageType, 5)
	for _, u := range []*tester{ann, bob} {
		over := expect[protocol.GameOver](t, u, protocol.GameOverMessageType, 0)
		assert.Equal(t, "checkmate", over.Reason)
		assert.Equal(t, "black", over.Winner)
	}

	_, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestMoveHandlerOutOfTime(t *testing.T) {
	ann, bob, g := pair(t, time.Hour)
	g.mu.Lock()
	g.whiteLeft = time.Millisecond
	g.since = time.Now().Add(-time.Second)
	g.mu.Unlock()

	ann.handle(context.Background(), request(t, protocol.MoveMessageType, 5, protocol.Move{UserID: bob.Info.ID, Move: protocol.Ply(mv("e2", "e4"))}))

	for _, u := range []*tester{ann, bob} {
		over := expect[protocol.GameOver](t, u, protocol.GameOverMessageType, 0)
		assert.Equal(t, "white ran out of time", over.Reason)
	}
}

func TestResignHandler(t *testing.T) {
	ann, bob, _ := pair(t, 0)

	assert.False(t, bob.handle(context.Background(), request(t, protocol.ResignMessageType, 5, protocol.Resign{UserID: ann.Info.ID})))

	over := expect[protocol.GameOver](t, ann, protocol.GameOverMessageType, 0)
	assert.Equal(t, protocol.GameOver{UserID: bob.Info.ID, Reason: "black resigns", Winner: "white"}, over)

	over = expect[protocol.GameOver](t, bob, protocol.GameOverMessageType, 0)
	assert.Equal(t, protocol.GameOver{UserID: ann.Info.ID, Reason: "black resigns", Winner: "white"}, over)

	_, ok := games.Edge(ann.Info.ID, bob.Info.ID)
	assert.False(t, ok)
}

func TestResignHandlerRefused(t *testing.T) {
	ann, _, _ := pair(t, 0)
	cat := newTester(t, "cat")

	ann.handle(context.Background(), request(t, protocol.ResignMessageType, 5, protocol.Resign{UserID: cat.Info.ID}))
	expectError(t, ann, 5, protocol.InvalidPayload, "no game with that user")
}

func TestDrawHandler(t *testing.T) {
	ann, bob, _ := pair(t, 0)

	assert.False(t, ann.handle(context.Background(), request(t, protocol.DrawMessageType, 5, protocol.Draw{UserID: bob.Info.ID})))

	notice := expect[protocol.Draw](t, bob, protocol.DrawMessageType, 0)
	assert.Equal(t, ann.Info.ID, notice.UserID)
	reply := expect[protocol.Draw](t, ann, protocol.DrawMessageType, 5)
	assert.Equal(t, bob.Info.ID, reply.UserID)

	assert.False(t, bob.handle(context.Background(), request(t, protocol.DrawMessageType, 6, protocol.Draw{UserID: ann.Info.ID})))

	for _, u := range []*tester{ann, bob} {
		over := expect[protocol.GameOver](t, u, protocol.GameOverMessageType, 0)
		assert.Equal(t, "draw agreed", over.Reason)
		assert.Empty(t, over.Winner)
	}
}

func TestDrawHandlerRefused(t *testing.T) {
	ann, bob, g := pair(t, 0)
	g.finish()

	ann.handle(context.Background(), request(t, protocol.DrawMessageType, 5, protocol.Draw{UserID: bob.Info.ID}))
	expectError(t, ann, 5, protocol.InvalidPayload, "game is over")
	bob.quiet(t)
}

func TestTakebackHandler(t *testing.T) {
	ann, bob, g := pair(t, 0)
	mustPlay(t, g, ann, mv("e2", "e4"))

	assert.False(t, ann.handle(context.Background(), request(t, protocol.TakebackMessageType, 5, protocol.Takeback{UserID: bob.Info.ID})))

	notice := expect[protocol.Takeback](t, bob, protocol.TakebackMessageType, 0)
	assert.Equal(t, protocol.Takeback{UserID: ann.Info.ID}, notice)
	reply := expect[protocol.Takeback](t, ann, protocol.TakebackMessageType, 5)
	assert.Equal(t, protocol.Takeback{UserID: bob.Info.ID}, reply)

	assert.False(t, bob.handle(context.Background(), request(t, protocol.TakebackMessageType, 6, protocol.Takeback{UserID: ann.Info.ID})))

	notice = expect[protocol.Takeback](t, ann, protocol.TakebackMessageType, 0)
	assert.Equal(t, protocol.Takeback{UserID: bob.Info.ID, Undone: 1}, notice)
	reply = expect[protocol.Takeback](t, bob, protocol.TakebackMessageType, 6)
	assert.Equal(t, protocol.Takeback{UserID: ann.Info.ID, Undone: 1}, reply)
}

func TestTakebackHandlerRefused(t *testing.T) {
	ann, bob, _ := pair(t, 0)

	ann.handle(context.Background(), request(t, protocol.TakebackMessageType, 5, protocol.Takeback{UserID: bob.Info.ID}))
	expectError(t, ann, 5, protocol.InvalidPayload, "nothing to take back")
	bob.quiet(t)
}

func TestEndGameOnce(t *testing.T) {
	ann, bob, g := pair(t, 0)

	endGame(context.Background(), ann.User, bob.User, "draw agreed", 0)
	endGame(context.Background(), bob.User, ann.User, "white resigns", chess.Black)

	for _, u := range []*tester{ann, bob} {
		over := expect[protocol.GameOver](t, u, protocol.GameOverMessageType, 0)
		assert.Equal(t, "draw agreed", over.Reason)
		u.quiet(t)
	}
	assert.True(t, g.ended)
}

func TestDropGames(t *testing.T) {
	ann, bob, g := pair(t, 0)
	cat := newTester(t, "cat")
	other := startPlaying(t, cat, ann, 0)

	dropGames(ann.Info.ID)

	over := expect[protocol.GameOver](t, bob, protocol.GameOverMessageType, 0)
	assert.Equal(t, protocol.GameOver{UserID: ann.Info.ID, Reason: "opponent left", Winner: "black"}, over)

	over = expect[protocol.GameOver](t, cat, protocol.GameOverMessageType, 0)
	assert.Equal(t, protocol.GameOver{UserID: ann.Info.ID, Reason: "opponent left", Winner: "white"}, over)

	ann.quiet(t)
	assert.True(t, g.ended)
	assert.True(t, other.ended)
	assert.Empty(t, games.Edges(ann.Info.ID))
}

func TestDropGamesFullQueue(t *testing.T) {
	ann, bob, g := pair(t, 0)
	bob.User.queue = make(chan any)

	dropGames(ann.Info.ID)

	assert.True(t, g.ended)
}
