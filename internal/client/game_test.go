package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

func TestNew(t *testing.T) {
	g := New(3 * time.Minute)

	assert.Equal(t, chess.White, g.white.Side())
	assert.Equal(t, chess.Black, g.black.Side())
	assert.Equal(t, 3*time.Minute, g.board.clock.Left(chess.White))
	assert.False(t, g.board.automatic(chess.White))
	assert.False(t, g.board.automatic(chess.Black))
}

func TestPlayer(t *testing.T) {
	white, black := NewHuman(chess.White), NewHuman(chess.Black)
	g := NewGame(newLocal(0), white, black)

	assert.Same(t, white, g.player(chess.White))
	assert.Same(t, black, g.player(chess.Black))
}

func TestEngineOpens(t *testing.T) {
	b := newLocal(0)
	engine := &scripted{side: chess.White, moves: []chess.Move{mv("d2", "d4")}}

	NewGame(b, engine, NewHuman(chess.Black))

	assert.Equal(t, byte('P'), b.Piece(sq("d4")))
	assert.Equal(t, chess.Black, b.Turn())
	assert.True(t, b.automatic(chess.White))
	assert.False(t, b.automatic(chess.Black))
}

func TestEngineAnswers(t *testing.T) {
	b := newLocal(0)
	NewGame(b, NewHuman(chess.White), &scripted{side: chess.Black, moves: []chess.Move{mv("e7", "e5")}})
	s := b.Screen()

	moves(t, b, s, "e2", "e4")

	assert.Equal(t, byte('p'), b.Piece(sq("e5")))
	assert.Equal(t, chess.White, b.Turn())
}

func TestEnginesPlayEachOther(t *testing.T) {
	b := newLocal(0)
	white := &scripted{side: chess.White, moves: []chess.Move{mv("f2", "f3"), mv("g2", "g4")}}
	black := &scripted{side: chess.Black, moves: []chess.Move{mv("e7", "e5"), mv("d8", "h4")}}

	NewGame(b, white, black)

	assert.True(t, b.over)
	assert.Equal(t, chess.Black, b.winner)
}
