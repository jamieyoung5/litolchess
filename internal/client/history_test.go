package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

func TestUndoMove(t *testing.T) {
	b := newLocal(time.Minute)
	s := b.Screen()
	moves(t, b, s, "e2", "e4")
	b.Tick(10 * time.Second)

	b.Undo()

	assert.Equal(t, chess.White, b.Turn())
	assert.Equal(t, byte('P'), b.Piece(sq("e2")))
	assert.Contains(t, b.status.Text, "took back ♙ to e4")
	assert.Equal(t, time.Minute, b.clock.Left(chess.Black))
	assert.Empty(t, b.history)
}

func TestUndoRestoresClock(t *testing.T) {
	b := newLocal(time.Minute)
	s := b.Screen()
	b.Tick(10 * time.Second)
	moves(t, b, s, "e2", "e4")

	b.Undo()

	assert.Equal(t, 50*time.Second, b.clock.Left(chess.White))
}

func TestUndoNothing(t *testing.T) {
	b := newLocal(0)

	b.Undo()

	assert.Contains(t, b.status.Text, "nothing to take back")
}

func TestUndoDropsPieceInHand(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()
	moves(t, b, s, "e2", "e4")
	pick(b, s, "e7")

	b.Undo()

	assert.Zero(t, b.holding)
	assert.Empty(t, b.legal)
}

func TestUndoResignation(t *testing.T) {
	b := newLocal(0)
	b.resign()
	require.True(t, b.over)

	b.Undo()

	assert.False(t, b.over)
	assert.Contains(t, b.status.Text, "took back the resignation")
}

func TestUndoDraw(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()
	b.proposeDraw()
	moves(t, b, s, "e2", "e4")
	b.proposeDraw()
	require.True(t, b.over)

	b.Undo()

	assert.False(t, b.over)
	assert.Equal(t, chess.White, b.offer)
	assert.Contains(t, b.status.Text, "took back the draw")
}

func TestUndoSkipsEngineReply(t *testing.T) {
	b := newLocal(0)
	NewGame(b, NewHuman(chess.White), &scripted{side: chess.Black, moves: []chess.Move{mv("e7", "e5")}})
	s := b.Screen()
	moves(t, b, s, "e2", "e4")
	require.Equal(t, byte('p'), b.Piece(sq("e5")))

	b.Undo()

	assert.Equal(t, chess.White, b.Turn())
	assert.Equal(t, byte('P'), b.Piece(sq("e2")))
	assert.Equal(t, byte('p'), b.Piece(sq("e7")))
	assert.Contains(t, b.status.Text, "took back ♟ to e5")
}

func TestResign(t *testing.T) {
	b := newLocal(0)

	b.resign()

	assert.True(t, b.over)
	assert.Equal(t, chess.Black, b.winner)
	assert.Equal(t, "white resigns\nblack wins", b.status.Text)

	b.resign()
	assert.Len(t, b.history, 1, "a finished game can't be resigned")
}

func TestProposeDraw(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	b.proposeDraw()
	assert.Equal(t, chess.White, b.offer)
	assert.Contains(t, b.status.Text, "white offers a draw")

	b.proposeDraw()
	assert.False(t, b.over, "offering twice isn't agreeing")

	moves(t, b, s, "e2", "e4")
	b.proposeDraw()

	assert.True(t, b.over)
	assert.True(t, b.drawn)
	assert.Equal(t, "draw agreed\ndraw", b.status.Text)

	b.proposeDraw()
	assert.Equal(t, "draw agreed\ndraw", b.status.Text)
}

func TestTimeLeft(t *testing.T) {
	assert.Zero(t, newLocal(0).timeLeft(chess.White))
	assert.Equal(t, time.Minute, newLocal(time.Minute).timeLeft(chess.Black))
}
