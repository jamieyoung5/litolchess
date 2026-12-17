package client

import (
	"time"

	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

const onlineHelp = "enter: pick up   d: draw   u: takeback   r: resign\nn/p: other games   b: lobby   +/-: size   q: quit"

// online is how a board played on a server reaches it. Moves go to the server
// and only land on the board once it sends them back.
type online struct {
	// side is the side we play.
	side chess.Side

	move     func(chess.Move)
	resign   func()
	draw     func()
	takeback func()
	// flip goes to another game, step places along.
	flip func(step int) stgui.Action

	// header names the game, and notice is news from the lobby, shown on
	// every game.
	header *widgets.Label
	notice *widgets.Label
}

func newOnlineBoard(limit time.Duration, o *online) *Board {
	b := NewBoard(chess.Start, NewClock(limit))
	b.online = o
	b.help.Text = onlineHelp

	if o.side == chess.Black {
		b.flipped = true
		// The cursor starts on our own king's pawn.
		b.curRow, b.curCol = b.orient(1, 4)
		b.draw()
	}

	b.setStatus("you play " + o.side.String())

	return b
}

// receive plays a move the server has accepted.
func (b *Board) receive(m chess.Move) {
	if !b.pos.Legal(m) {
		b.setStatus("out of step with the server")
		return
	}

	b.Apply(m)
}

// takeBack undoes moves the server has agreed to take back.
func (b *Board) takeBack(n int) {
	var undone string
	for range n {
		if what, ok := b.undoOne(); ok {
			undone = what
		}
	}

	b.setStatus("took back " + undone)
	b.draw()
}

// offered shows a draw or takeback asked for by side.
func (b *Board) offered(what string, side chess.Side) {
	if side == b.online.side {
		b.setStatus("you asked for a " + what)
		return
	}

	key := "d"
	if what == "takeback" {
		key = "u"
	}
	b.setStatus(side.String() + " asks for a " + what + "   " + key + ": agree")
}

// setClock takes the server's count of the time left.
func (b *Board) setClock(white, black time.Duration) {
	if b.clock.On() {
		b.clock.white, b.clock.black = white, black
		b.refresh()
	}
}

// stop ends the game for a reason the server gave. A game the board already
// saw end keeps its own ending.
func (b *Board) stop(reason string, winner chess.Side) {
	if b.over {
		return
	}

	b.winner = winner
	b.end(reason)
}

// ourTurn reports whether it's the side at this keyboard to move.
func (b *Board) ourTurn() bool {
	return b.online == nil || b.pos.Turn() == b.online.side
}

// onlineKey handles the keys that mean something else online, and reports
// whether it did.
func (b *Board) onlineKey(key rune) (stgui.Action, bool) {
	o := b.online

	switch key {
	case 'u':
		if !b.over {
			o.takeback()
		}
	case 'd':
		if !b.over {
			o.draw()
		}
	case 'r':
		if !b.over {
			o.resign()
		}
	case 'b':
		return stgui.Close(), true
	case 'n':
		return o.flip(1), true
	case 'p':
		return o.flip(-1), true
	default:
		return stgui.Stay(), false
	}

	return stgui.Stay(), true
}
