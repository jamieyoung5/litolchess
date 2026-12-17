package client

import "github.com/jamieyoung5/litolchess/internal/chess"

// Player commands one side.
type Player interface {
	Side() chess.Side
}

// Engine is a player that picks its own moves. A player that isn't one moves
// with the board's cursor instead.
type Engine interface {
	Player
	Move(board *Board) chess.Move
}

// Human moves with the cursor, so it has no Move of its own.
type Human struct {
	side chess.Side
}

func NewHuman(side chess.Side) *Human {
	return &Human{side: side}
}

func (h *Human) Side() chess.Side {
	return h.side
}
