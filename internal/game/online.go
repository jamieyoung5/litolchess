package game

import "github.com/jamieyoung5/littolchess/internal/chess"

// online is how a board played on a server reaches it. Moves go to the server
// and only land on the board once it sends them back.
type online struct {
	// side is the side we play.
	side   chess.Side
	move   func(chess.Move)
	resign func()
}

func newOnlineBoard(side chess.Side, move func(chess.Move), resign func()) *Board {
	b := NewBoard(chess.Start, nil)
	b.online = &online{side: side, move: move, resign: resign}
	b.setStatus("you play " + side.String() + "   enter: pick up   r: resign\n+/-: size   b: back   q: quit")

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
