package client

import (
	"testing"

	"github.com/jamieyoung5/stgui"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

var enter = stgui.Input{Key: stgui.KeyEnter, Control: stgui.ControlSelect}

func key(r rune) stgui.Input {
	return stgui.Input{Key: stgui.Key(string(r))}
}

// sq is a square written "e4", as a row and column.
func sq(s string) (int, int) {
	return chess.Size - int(s[1]-'0'), int(s[0] - 'a')
}

// mv is a move written as two squares.
func mv(from, to string) chess.Move {
	fr, fc := sq(from)
	tr, tc := sq(to)
	return chess.Move{FromRow: fr, FromCol: fc, ToRow: tr, ToCol: tc}
}

// pick puts the cursor on a square of the board and presses enter.
func pick(b *Board, s *stgui.Screen, square string) stgui.Action {
	r, c := b.orient(sq(square))
	s.Cursor.MoveTo(r, c)

	return s.Cursor.Select(enter)
}

// moves plays each pair of squares through the cursor.
func moves(t *testing.T, b *Board, s *stgui.Screen, squares ...string) {
	t.Helper()

	for i := 0; i < len(squares); i += 2 {
		pick(b, s, squares[i])
		pick(b, s, squares[i+1])
		require.NotContains(t, b.status.Text, "can't", squares[i:i+2])
	}
}

// screenOf is the screen an action opens.
func screenOf(t *testing.T, a stgui.Action) *stgui.Screen {
	t.Helper()

	s := a.Screen()
	require.NotNil(t, s, "%s opens no screen", a)

	return s
}

// scripted is an engine that plays the moves it's given.
type scripted struct {
	side  chess.Side
	moves []chess.Move
}

func (s *scripted) Side() chess.Side {
	return s.side
}

func (s *scripted) Move(*Board) chess.Move {
	m := s.moves[0]
	s.moves = s.moves[1:]
	return m
}
