package chess

import (
	"maps"
	"strconv"
	"strings"
)

// fiftyMoves is the rule in halfmoves: fifty each.
const fiftyMoves = 100

// castleSquares are the king and rook homes, the only squares whose history
// changes what a position allows.
var castleSquares = [][2]int{{7, 4}, {7, 0}, {7, 7}, {0, 4}, {0, 0}, {0, 7}}

// Start is where every game begins.
var Start = [Size]string{
	"rnbqkbnr",
	"pppppppp",
	"........",
	"........",
	"........",
	"........",
	"PPPPPPPP",
	"RNBQKBNR",
}

// Position is the state of a game as far as the rules care.
type Position struct {
	pieces [Size][Size]byte
	turn   Side

	// passantRow and passantCol are the square a pawn just stepped over, off
	// the board when there isn't one.
	passantRow, passantCol int

	// moved records squares whose piece has been disturbed, which is all
	// castling needs to know.
	moved [Size][Size]bool

	// halfmoves since the last pawn move or capture, for the fifty-move rule.
	halfmoves int

	// seen counts how often each position has come up, and repeats is the
	// count for the one on the board now.
	seen    map[string]int
	repeats int
}

// Played is what a move did, for describing it.
type Played struct {
	Piece, Taken, Promoted byte
	Castled                bool
}

// NewPosition sets up ranks given top to bottom, '.' for an empty square,
// with white to move.
func NewPosition(ranks [Size]string) Position {
	p := Position{
		turn:       White,
		passantRow: -1,
		passantCol: -1,
		seen:       map[string]int{},
	}

	for row, rank := range ranks {
		for col := range rank {
			if rank[col] != '.' {
				p.pieces[row][col] = rank[col]
			}
		}
	}

	p.seen[p.key()] = 1
	p.repeats = 1

	return p
}

// Clone is a copy that shares nothing with p.
func (p Position) Clone() Position {
	p.seen = maps.Clone(p.seen)
	return p
}

// Turn is the side to move.
func (p *Position) Turn() Side {
	return p.turn
}

// Piece is what stands on a square, or zero if nothing does. Squares off the
// board are empty.
func (p *Position) Piece(row, col int) byte {
	return at(&p.pieces, row, col)
}

// Legal reports whether m is a legal move for the side to move.
func (p *Position) Legal(m Move) bool {
	if !p.holds(m.FromRow, m.FromCol, p.turn) {
		return false
	}

	switch m.Promote {
	case 0, 'Q', 'R', 'B', 'N':
	default:
		return false
	}

	for _, l := range p.Moves(m.FromRow, m.FromCol) {
		if l.ToRow == m.ToRow && l.ToCol == m.ToCol {
			return true
		}
	}

	return false
}

// Apply moves a piece and passes the turn. It asks no questions: check Legal
// first if the move might not be.
func (p *Position) Apply(m Move) Played {
	piece := p.pieces[m.FromRow][m.FromCol]
	played := Played{Piece: piece, Taken: p.pieces[m.ToRow][m.ToCol]}

	// Taken in passing, so the square moved to was empty and the pawn that
	// goes is the one alongside.
	if kind(piece) == 'P' && m.ToRow == p.passantRow && m.ToCol == p.passantCol && m.FromCol != m.ToCol {
		played.Taken = p.pieces[m.FromRow][m.ToCol]
	}

	played.Castled = kind(piece) == 'K' && abs(m.ToCol-m.FromCol) == 2

	if Promotes(piece, m.ToRow) {
		played.Promoted = PieceOf(SideOf(piece), promotionOf(m))
	}

	p.moved[m.FromRow][m.FromCol] = true
	p.moved[m.ToRow][m.ToCol] = true

	p.passantRow, p.passantCol = applyTo(&p.pieces, m, p.passantRow, p.passantCol)

	p.turn = p.turn.Other()

	// A pawn move or a capture can never be undone, so both reset the count
	// and make every earlier position unreachable.
	if kind(piece) == 'P' || played.Taken != 0 {
		p.halfmoves = 0
		clear(p.seen)
	} else {
		p.halfmoves++
	}

	key := p.key()
	p.seen[key]++
	p.repeats = p.seen[key]

	return played
}

// Outcome is why the game is over, or empty if it isn't. Winner is zero for
// a draw.
func (p *Position) Outcome() (reason string, winner Side) {
	switch {
	case !p.hasMoves(p.turn):
		if p.InCheck(p.turn) {
			return "checkmate", p.turn.Other()
		}

		return "stalemate", 0

	case insufficient(&p.pieces):
		return "dead position", 0

	case p.repeats >= 3:
		return "threefold repetition", 0

	case p.halfmoves >= fiftyMoves:
		return "fifty-move rule", 0
	}

	return "", 0
}

// key identifies a position for the repetition count: the pieces, who is to
// move, what may still castle and any square open to capture in passing.
func (p *Position) key() string {
	var sb strings.Builder
	sb.Grow(Size*Size + len(castleSquares) + 2)

	for row := range Size {
		for col := range Size {
			piece := p.pieces[row][col]
			if piece == 0 {
				piece = '.'
			}

			sb.WriteByte(piece)
		}
	}

	sb.WriteByte(byte(p.turn))

	for _, s := range castleSquares {
		if p.moved[s[0]][s[1]] {
			sb.WriteByte('-')
		} else {
			sb.WriteByte('+')
		}
	}

	return sb.String() + strconv.Itoa(p.passantCol)
}
