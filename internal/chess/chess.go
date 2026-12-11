// Package chess holds the rules, with nothing about how a game is shown.
package chess

// Size is the number of ranks and files.
const Size = 8

// Side is the army a player commands.
type Side byte

const (
	White Side = 'w'
	Black Side = 'b'
)

func (s Side) String() string {
	if s == White {
		return "white"
	}
	return "black"
}

// ParseSide reads a side written by String.
func ParseSide(s string) (Side, bool) {
	switch s {
	case "white":
		return White, true
	case "black":
		return Black, true
	}

	return 0, false
}

// Other is the side that moves next.
func (s Side) Other() Side {
	if s == White {
		return Black
	}
	return White
}

// Move is a piece going from one square to another.
type Move struct {
	FromRow int `json:"from_row"`
	FromCol int `json:"from_col"`
	ToRow   int `json:"to_row"`
	ToCol   int `json:"to_col"`

	// Promote is what a pawn reaching the far rank becomes, given uppercase.
	// Zero means a queen, so a move needs it only for an underpromotion.
	Promote byte `json:"promote,omitempty"`
}

// SideOf is which army a piece belongs to. Uppercase is white.
func SideOf(piece byte) Side {
	if piece >= 'a' && piece <= 'z' {
		return Black
	}
	return White
}

// PieceOf is side's version of a piece kind, which is given uppercase.
func PieceOf(side Side, k byte) byte {
	if side == Black {
		return k - 'A' + 'a'
	}

	return k
}

// Promotes reports whether a move lands a pawn on the far rank.
func Promotes(piece byte, toRow int) bool {
	return kind(piece) == 'P' && (toRow == 0 || toRow == Size-1)
}

// kind is a piece without its side, so 'p' and 'P' are both pawns.
func kind(piece byte) byte {
	if piece >= 'a' && piece <= 'z' {
		return piece - 'a' + 'A'
	}

	return piece
}

// promotionOf is what a move promotes to, a queen unless it says otherwise.
func promotionOf(m Move) byte {
	if m.Promote == 0 {
		return 'Q'
	}

	return m.Promote
}

func move(fromRow, fromCol, toRow, toCol int) Move {
	return Move{FromRow: fromRow, FromCol: fromCol, ToRow: toRow, ToCol: toCol}
}

func onBoard(row, col int) bool {
	return row >= 0 && row < Size && col >= 0 && col < Size
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}
