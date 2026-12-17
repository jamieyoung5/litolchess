package client

import (
	"testing"
	"time"

	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/widgets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

// calls records what an online board asked of the server.
type calls struct {
	moves                     []chess.Move
	resigns, draws, takebacks int
	flips                     []int
}

func newRemote(side chess.Side, limit time.Duration) (*Board, *calls) {
	c := &calls{}
	b := newOnlineBoard(limit, &online{
		side:     side,
		move:     func(m chess.Move) { c.moves = append(c.moves, m) },
		resign:   func() { c.resigns++ },
		draw:     func() { c.draws++ },
		takeback: func() { c.takebacks++ },
		flip: func(step int) stgui.Action {
			c.flips = append(c.flips, step)
			return stgui.Replace(stgui.NewScreen(nil))
		},
		header: widgets.NewLabel("vs bob"),
		notice: widgets.NewLabel("news"),
	})

	return b, c
}

func TestNewOnlineBoardWhite(t *testing.T) {
	b, _ := newRemote(chess.White, 0)

	assert.False(t, b.flipped)
	assert.Equal(t, onlineHelp, b.help.Text)
	assert.Equal(t, "you play white\nwhite to move", b.status.Text)
	assert.Equal(t, [2]int{startRow, startCol}, [2]int{b.curRow, b.curCol})
}

func TestNewOnlineBoardBlack(t *testing.T) {
	b, _ := newRemote(chess.Black, 0)

	assert.True(t, b.flipped)
	assert.Equal(t, "you play black\nwhite to move", b.status.Text)

	row, col := b.orient(b.curRow, b.curCol)
	assert.Equal(t, "e7", square(row, col))
	assert.Contains(t, b.grid.Get(b.curRow, b.curCol), "[♟]")
}

func TestOnlineScreen(t *testing.T) {
	b, _ := newRemote(chess.White, 0)

	out := b.Screen().Render()

	assert.Contains(t, out, "vs bob")
	assert.Contains(t, out, "news")
	assert.Contains(t, out, "n/p: other games")
}

func TestOnlineMoveGoesToServer(t *testing.T) {
	b, c := newRemote(chess.White, 0)
	s := b.Screen()

	pick(b, s, "e2")
	pick(b, s, "e4")

	assert.Equal(t, []chess.Move{mv("e2", "e4")}, c.moves)
	assert.Equal(t, chess.White, b.Turn(), "the board waits for the server")
	assert.Contains(t, b.status.Text, "waiting for the server")
	assert.Zero(t, b.holding)
}

func TestOnlineWaitsForOpponent(t *testing.T) {
	b, c := newRemote(chess.Black, 0)
	s := b.Screen()

	pick(b, s, "e7")

	assert.Contains(t, b.status.Text, "waiting for your opponent")
	assert.Zero(t, b.holding)
	assert.Empty(t, c.moves)
}

func TestReceive(t *testing.T) {
	b, _ := newRemote(chess.Black, 0)

	b.receive(mv("e2", "e4"))

	assert.Equal(t, byte('P'), b.Piece(sq("e4")))
	assert.True(t, b.ourTurn())
}

func TestReceiveOutOfStep(t *testing.T) {
	b, _ := newRemote(chess.Black, 0)

	b.receive(mv("e2", "e5"))

	assert.Contains(t, b.status.Text, "out of step with the server")
	assert.Equal(t, chess.White, b.Turn())
}

func TestTakeBackMoves(t *testing.T) {
	b, _ := newRemote(chess.White, 0)
	b.receive(mv("e2", "e4"))
	b.receive(mv("e7", "e5"))

	b.takeBack(2)

	assert.Equal(t, chess.White, b.Turn())
	assert.Equal(t, byte('P'), b.Piece(sq("e2")))
	assert.Contains(t, b.status.Text, "took back ♙ to e4")
}

func TestOffered(t *testing.T) {
	b, _ := newRemote(chess.White, 0)

	b.offered("draw", chess.White)
	assert.Contains(t, b.status.Text, "you asked for a draw")

	b.offered("draw", chess.Black)
	assert.Contains(t, b.status.Text, "black asks for a draw   d: agree")

	b.offered("takeback", chess.Black)
	assert.Contains(t, b.status.Text, "black asks for a takeback   u: agree")
}

func TestSetClock(t *testing.T) {
	b, _ := newRemote(chess.White, time.Minute)

	b.setClock(30*time.Second, 40*time.Second)

	assert.Equal(t, 30*time.Second, b.clock.Left(chess.White))
	assert.Equal(t, 40*time.Second, b.clock.Left(chess.Black))
	assert.Contains(t, b.status.Text, "[♔ 0:30]    ♚ 0:40 ")
}

func TestSetClockUntimed(t *testing.T) {
	b, _ := newRemote(chess.White, 0)

	b.setClock(30*time.Second, 40*time.Second)

	assert.Zero(t, b.clock.white)
	assert.NotContains(t, b.status.Text, "0:30")
}

func TestStop(t *testing.T) {
	b, _ := newRemote(chess.White, 0)

	b.stop("black resigns", chess.White)

	assert.True(t, b.over)
	assert.Equal(t, "black resigns\nwhite wins", b.status.Text)

	b.stop("opponent left", chess.Black)
	assert.Equal(t, chess.White, b.winner, "the first ending stands")
}

func TestStopDraw(t *testing.T) {
	b, _ := newRemote(chess.White, 0)

	b.stop("draw agreed", 0)

	assert.True(t, b.drawn)
	assert.Equal(t, "draw agreed\ndraw", b.status.Text)
}

func TestOurTurn(t *testing.T) {
	assert.True(t, newLocal(0).ourTurn())

	white, _ := newRemote(chess.White, 0)
	assert.True(t, white.ourTurn())

	black, _ := newRemote(chess.Black, 0)
	assert.False(t, black.ourTurn())
}

func TestOnlineKeys(t *testing.T) {
	b, c := newRemote(chess.White, 0)
	s := b.Screen()

	for _, r := range "udr" {
		assert.Equal(t, "Stay", s.Cursor.Select(key(r)).String())
	}
	assert.Equal(t, 1, c.takebacks)
	assert.Equal(t, 1, c.draws)
	assert.Equal(t, 1, c.resigns)
	assert.False(t, b.over, "the server decides when it's over")

	assert.Equal(t, "Close", s.Cursor.Select(key('b')).String())
	assert.Equal(t, "Replace", s.Cursor.Select(key('n')).String())
	assert.Equal(t, "Replace", s.Cursor.Select(key('p')).String())
	assert.Equal(t, []int{1, -1}, c.flips)

	assert.Equal(t, "Quit", s.Cursor.Select(key('q')).String())
	s.Cursor.Select(key('+'))
	assert.Equal(t, 1, b.size)
}

func TestOnlineKeysWhenOver(t *testing.T) {
	b, c := newRemote(chess.White, 0)
	s := b.Screen()
	b.stop("checkmate", chess.Black)

	for _, r := range "udr" {
		s.Cursor.Select(key(r))
	}

	assert.Zero(t, c.takebacks)
	assert.Zero(t, c.draws)
	assert.Zero(t, c.resigns)
	assert.Contains(t, b.status.Text, "checkmate", "u doesn't fall through to a local undo")
}

func TestOnlineTickLeavesTimeToServer(t *testing.T) {
	b, _ := newRemote(chess.White, time.Second)

	b.Tick(time.Second)

	require.Zero(t, b.clock.Left(chess.White))
	assert.False(t, b.over)
	assert.Contains(t, b.status.Text, "[♔ 0:00]")
}
