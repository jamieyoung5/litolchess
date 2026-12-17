package client

import (
	"strings"
	"testing"
	"time"

	"github.com/jamieyoung5/stgui/widgets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

func newLocal(limit time.Duration) *Board {
	return NewBoard(chess.Start, NewClock(limit))
}

func TestNewBoard(t *testing.T) {
	b := newLocal(0)

	assert.Equal(t, chess.White, b.Turn())
	assert.Equal(t, byte('K'), b.Piece(sq("e1")))
	assert.Equal(t, "white to move", b.status.Text)
	assert.Equal(t, localHelp, b.help.Text)
	assert.Equal(t, startRow, b.curRow)
	assert.Equal(t, startCol, b.curCol)
}

func TestScreenShowsBoardStatusAndHelp(t *testing.T) {
	b := newLocal(0)

	out := b.Screen().Render()

	assert.Contains(t, out, "♔")
	assert.Contains(t, out, "white to move")
	assert.Contains(t, out, "u: undo")
}

func TestPickUp(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	pick(b, s, "e2")

	assert.Equal(t, "holding ♙ from e2", b.status.Text[:strings.Index(b.status.Text, "\n")])
	assert.Equal(t, byte('P'), b.holding)
	assert.True(t, reaches(b.legal, "e4"))
	assert.Contains(t, b.grid.Get(sq("e3")), dot)
}

func TestPickUpRefused(t *testing.T) {
	for _, tc := range []struct {
		square string
		want   string
	}{
		{"e4", "e4 is empty"},
		{"e7", "e7 is black's"},
		{"a1", "♖ on a1 has nowhere to go"},
	} {
		b := newLocal(0)
		s := b.Screen()

		pick(b, s, tc.square)

		assert.Contains(t, b.status.Text, tc.want)
		assert.Zero(t, b.holding)
	}
}

func TestPutBack(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	pick(b, s, "e2")
	pick(b, s, "e2")

	assert.Contains(t, b.status.Text, "put ♙ back on e2")
	assert.Zero(t, b.holding)
	assert.Empty(t, b.legal)
}

func TestCannotGoThere(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	pick(b, s, "e2")
	pick(b, s, "e5")

	assert.Contains(t, b.status.Text, "♙ can't go to e5")
	assert.Equal(t, byte('P'), b.holding)
}

func TestMoveByCursor(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	moves(t, b, s, "e2", "e4")

	assert.Equal(t, "♙ to e4\nblack to move", b.status.Text)
	assert.Equal(t, byte('P'), b.Piece(sq("e4")))
	assert.Zero(t, b.holding)
}

func TestPromoteByCursor(t *testing.T) {
	b := NewBoard([chess.Size]string{
		"....k...",
		"P.......",
		"........",
		"........",
		"........",
		"........",
		"........",
		"....K...",
	}, nil)
	s := b.Screen()

	pick(b, s, "a7")
	action := pick(b, s, "a8")
	require.Equal(t, "Push", action.String())
	assert.Equal(t, chess.White, b.Turn(), "nothing played until a piece is chosen")

	menu := screenOf(t, action)
	menu.Cursor.MoveTo(0, 3)
	assert.Equal(t, "Close", menu.Cursor.Select(enter).String())

	assert.Equal(t, byte('N'), b.Piece(sq("a8")))
	assert.Contains(t, b.status.Text, "♙ to a8, becomes ♘")
}

func TestEnterAfterGameOverCloses(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()
	b.resign()

	assert.Equal(t, "Close", pick(b, s, "e2").String())
}

func TestKeys(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	assert.Equal(t, "Quit", s.Cursor.Select(key('q')).String())
	assert.Equal(t, "Stay", s.Cursor.Select(key('x')).String())

	s.Cursor.Select(key('+'))
	assert.Equal(t, 1, b.size)
	s.Cursor.Select(key('-'))
	assert.Equal(t, 0, b.size)

	s.Cursor.Select(key('u'))
	assert.Contains(t, b.status.Text, "nothing to take back")

	s.Cursor.Select(key('d'))
	assert.Contains(t, b.status.Text, "white offers a draw")

	s.Cursor.Select(key('r'))
	assert.True(t, b.over)
}

func TestCheckmateEndsGame(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	moves(t, b, s, "f2", "f3", "e7", "e5", "g2", "g4", "d8", "h4")

	assert.True(t, b.over)
	assert.False(t, b.drawn)
	assert.Equal(t, chess.Black, b.winner)
	assert.Equal(t, "♛ to h4, checkmate\nblack wins", b.status.Text)
}

func TestInCheckShown(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	moves(t, b, s, "e2", "e4", "f7", "f6", "d1", "h5")

	assert.Contains(t, b.status.Text, "black to move, in check")
}

func TestApplyDeclinesDraw(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	b.proposeDraw()
	moves(t, b, s, "e2", "e4")
	assert.Equal(t, chess.White, b.offer, "the offer stands through the offerer's own move")

	moves(t, b, s, "e7", "e5")
	assert.Zero(t, b.offer)
}

func TestTick(t *testing.T) {
	b := newLocal(time.Minute)

	b.Tick(10 * time.Second)

	assert.Equal(t, 50*time.Second, b.clock.Left(chess.White))
	assert.Equal(t, time.Minute, b.clock.Left(chess.Black))
	assert.Contains(t, b.status.Text, "[♔ 0:50]    ♚ 1:00 ")
}

func TestTickUntimed(t *testing.T) {
	b := newLocal(0)

	b.Tick(time.Hour)

	assert.False(t, b.over)
	assert.Equal(t, "white to move", b.status.Text)
}

func TestTickRunsOut(t *testing.T) {
	b := newLocal(time.Minute)

	b.Tick(time.Minute)

	assert.True(t, b.over)
	assert.Equal(t, chess.Black, b.winner)
	assert.Contains(t, b.status.Text, "white ran out of time")
	assert.Contains(t, b.status.Text, "black wins")

	b.Tick(time.Minute)
	assert.Equal(t, time.Minute, b.clock.Left(chess.Black), "a finished game's clock stays put")
}

func TestSideClockStopsWhenOver(t *testing.T) {
	b := newLocal(time.Minute)
	b.resign()

	assert.Equal(t, " ♔ 1:00 ", b.sideClock(chess.White))
}

func TestResize(t *testing.T) {
	b := newLocal(0)

	b.Resize(-1)
	assert.Equal(t, 0, b.size)

	for range len(squareSizes) + 1 {
		b.Resize(1)
	}
	assert.Equal(t, len(squareSizes)-1, b.size)

	w, h := b.square()
	assert.Equal(t, squareSizes[len(squareSizes)-1], [2]int{w, h})
	assert.Equal(t, w, b.grid.Style.MinCellWidth)
	assert.Len(t, strings.Split(b.grid.Get(0, 0).(string), "\n"), h)
}

func TestOrient(t *testing.T) {
	b := newLocal(0)
	r, c := b.orient(1, 2)
	assert.Equal(t, [2]int{1, 2}, [2]int{r, c})

	b.flipped = true
	r, c = b.orient(1, 2)
	assert.Equal(t, [2]int{6, 5}, [2]int{r, c})
}

func TestViewRendersCoordinates(t *testing.T) {
	for _, tc := range []struct {
		flipped     bool
		first, last string
		files       string
	}{
		{false, "8", "1", "a  b  c  d  e  f  g  h"},
		{true, "1", "8", "h  g  f  e  d  c  b  a"},
	} {
		b := newLocal(0)
		b.flipped = tc.flipped
		b.draw()
		lines := view{Container: widgets.NewContainer(b.grid), board: b}.RenderLines()

		require.Len(t, lines, chess.Size+1)
		assert.Equal(t, tc.first, strip(lines[0])[:1])
		assert.Equal(t, tc.last, strip(lines[chess.Size-1])[:1])
		assert.Equal(t, tc.files, strings.TrimSpace(strip(lines[chess.Size])))
	}
}

func TestFilesLineCentred(t *testing.T) {
	b := newLocal(0)
	b.Resize(1)

	line := strip(b.filesLine(5))

	assert.Equal(t, "   a    b    c    d    e    f    g    h", line)
}

func TestCellAtSkipsRankDigits(t *testing.T) {
	b := newLocal(0)
	v := view{Container: widgets.NewContainer(b.grid), board: b}
	v.Render()

	row, col, ok := v.CellAt(1, 0)
	assert.True(t, ok)
	assert.Equal(t, 0, row)
	assert.Equal(t, 0, col)

	_, col, ok = v.CellAt(1+3, 0)
	assert.True(t, ok)
	assert.Equal(t, 1, col)

	_, _, ok = v.CellAt(0, 0)
	assert.False(t, ok)
}

func TestViewSelectRedrawsCursor(t *testing.T) {
	b := newLocal(0)
	s := b.Screen()

	s.Cursor.MoveTo(0, 0)
	s.Cursor.Select(key('x'))

	assert.Equal(t, 0, b.curRow)
	assert.Equal(t, 0, b.curCol)
	assert.Contains(t, b.grid.Get(0, 0), "[♜]")
}

func TestMoveText(t *testing.T) {
	for _, tc := range []struct {
		played chess.Played
		m      chess.Move
		want   string
	}{
		{chess.Played{Piece: 'P'}, mv("e2", "e4"), "♙ to e4"},
		{chess.Played{Piece: 'N', Taken: 'p'}, mv("f3", "e5"), "♘ takes ♟ on e5"},
		{chess.Played{Piece: 'P', Promoted: 'Q'}, mv("a7", "a8"), "♙ to a8, becomes ♕"},
		{chess.Played{Piece: 'P', Taken: 'r', Promoted: 'N'}, mv("a7", "b8"), "♙ takes ♜ on b8, becomes ♘"},
		{chess.Played{Piece: 'K', Castled: true}, mv("e1", "g1"), "♔ castles kingside"},
		{chess.Played{Piece: 'k', Castled: true}, mv("e8", "c8"), "♚ castles queenside"},
	} {
		assert.Equal(t, tc.want, moveText(tc.played, tc.m))
	}
}

func TestSquareText(t *testing.T) {
	for _, tc := range []struct {
		name           string
		piece          byte
		target, cursor bool
		w, h           int
		want           string
	}{
		{"empty", 0, false, false, 3, 1, "   "},
		{"piece", 'K', false, false, 3, 1, " ♔ "},
		{"target", 0, true, false, 3, 1, " " + dot + " "},
		{"capture", 'p', true, false, 3, 1, "(♟)"},
		{"cursor", 'p', true, true, 3, 1, "[♟]"},
		{"wide", 'K', false, false, 5, 1, "  ♔  "},
		{"tall", 'K', false, false, 5, 2, "  ♔  \n     "},
		{"taller", 'K', false, true, 7, 3, "       \n  [♔]  \n       "},
	} {
		assert.Equal(t, tc.want, squareText(tc.piece, tc.target, tc.cursor, tc.w, tc.h), tc.name)
	}
}

func TestCanReach(t *testing.T) {
	legal := []chess.Move{mv("e2", "e3"), mv("e2", "e4")}

	assert.True(t, reaches(legal, "e4"))
	assert.False(t, reaches(legal, "e5"))
	assert.False(t, reaches(nil, "e4"))
}

func TestSquareName(t *testing.T) {
	assert.Equal(t, "a8", square(0, 0))
	assert.Equal(t, "h1", square(7, 7))
	assert.Equal(t, "e4", square(sq("e4")))
}

func TestKing(t *testing.T) {
	assert.Equal(t, byte('K'), king(chess.White))
	assert.Equal(t, byte('k'), king(chess.Black))
}

func TestGlyph(t *testing.T) {
	assert.Equal(t, "♔", glyph('K'))
	assert.Equal(t, "♟", glyph('p'))
}

// strip takes the escape codes out of a line.
func strip(s string) string {
	for _, code := range []string{styleCoord, reset} {
		s = strings.ReplaceAll(s, code, "")
	}
	return s
}

// reaches is canReach for a square written "e4".
func reaches(legal []chess.Move, square string) bool {
	row, col := sq(square)
	return canReach(legal, row, col)
}
