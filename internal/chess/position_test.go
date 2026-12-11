package chess

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func perft(p Position, depth int) int {
	if depth == 0 {
		return 1
	}
	n := 0
	for r := range Size {
		for c := range Size {
			if !p.holds(r, c, p.turn) {
				continue
			}
			for _, m := range p.Moves(r, c) {
				if !p.Legal(m) {
					panic("generated move not legal")
				}
				next := p.Clone()
				next.Apply(m)
				n += perft(next, depth-1)
			}
		}
	}
	return n
}

func TestPerft(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rows  [Size]string
		depth int
		want  int
	}{
		{"start", Start, 4, 197281},
		{"kiwipete", [Size]string{"r...k..r", "p.ppqpb.", "bn..pnp.", "...PN...", ".p..P...", "..N..Q.p", "PPPBBPPP", "R...K..R"}, 3, 97862},
		{"pos3", [Size]string{"........", "..p.....", "...p....", "KP.....r", ".R...p.k", "........", "....P.P.", "........"}, 4, 43238},
	} {
		if got := perft(NewPosition(tc.rows), tc.depth); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

// sq is a square written "e4", as a row and column.
func sq(s string) (int, int) {
	return Size - int(s[1]-'0'), int(s[0] - 'a')
}

// mv is a move written as two squares.
func mv(from, to string) Move {
	fr, fc := sq(from)
	tr, tc := sq(to)
	return Move{FromRow: fr, FromCol: fc, ToRow: tr, ToCol: tc}
}

// play applies moves, failing if one isn't legal.
func play(t *testing.T, p *Position, moves ...Move) {
	t.Helper()
	for _, m := range moves {
		require.True(t, p.Legal(m), "%+v", m)
		p.Apply(m)
	}
}

func piece(p *Position, s string) byte {
	return p.Piece(sq(s))
}

func TestNewPosition(t *testing.T) {
	p := NewPosition(Start)

	assert.Equal(t, White, p.Turn())
	assert.Equal(t, byte('K'), piece(&p, "e1"))
	assert.Equal(t, byte('q'), piece(&p, "d8"))
	assert.Equal(t, byte(0), piece(&p, "e4"))
	assert.Equal(t, byte(0), p.Piece(-1, 0))
	assert.Equal(t, byte(0), p.Piece(0, Size))
}

func TestCloneSharesNothing(t *testing.T) {
	p := NewPosition(Start)
	c := p.Clone()

	play(t, &c, mv("g1", "f3"), mv("g8", "f6"), mv("f3", "g1"), mv("f6", "g8"))

	assert.Equal(t, White, p.Turn())
	assert.Equal(t, byte('N'), piece(&p, "g1"))
	assert.Equal(t, 1, p.seen[p.key()])
	assert.Equal(t, 2, c.seen[c.key()])
}

func TestLegal(t *testing.T) {
	p := NewPosition(Start)

	assert.True(t, p.Legal(mv("e2", "e4")))
	assert.True(t, p.Legal(mv("g1", "f3")))
	assert.False(t, p.Legal(mv("e2", "e5")), "too far")
	assert.False(t, p.Legal(mv("e7", "e5")), "not their turn")
	assert.False(t, p.Legal(mv("e4", "e5")), "empty square")
	assert.False(t, p.Legal(mv("d1", "d3")), "blocked")

	bad := mv("e2", "e4")
	bad.Promote = 'K'
	assert.False(t, p.Legal(bad), "promote to a king")
}

func TestMovesFromStart(t *testing.T) {
	p := NewPosition(Start)

	assert.Len(t, p.Moves(sq("e2")), 2)
	assert.Len(t, p.Moves(sq("b1")), 2)
	assert.Empty(t, p.Moves(sq("a1")))
	assert.Empty(t, p.Moves(sq("e4")))
}

func TestPinnedPieceCannotMove(t *testing.T) {
	p := NewPosition([Size]string{
		"....r..k",
		"........",
		"........",
		"........",
		"........",
		"........",
		"....B...",
		"....K...",
	})

	assert.Empty(t, p.Moves(sq("e2")))
}

func TestInCheck(t *testing.T) {
	p := NewPosition([Size]string{
		"....r..k",
		"........",
		"........",
		"........",
		"........",
		"........",
		"........",
		"....K...",
	})

	assert.True(t, p.InCheck(White))
	assert.False(t, p.InCheck(Black))
}

func TestApplyDescribesMove(t *testing.T) {
	p := NewPosition(Start)

	played := p.Apply(mv("e2", "e4"))

	assert.Equal(t, Played{Piece: 'P'}, played)
	assert.Equal(t, Black, p.Turn())
	assert.Equal(t, byte('P'), piece(&p, "e4"))
	assert.Equal(t, byte(0), piece(&p, "e2"))
}

func TestApplyCapture(t *testing.T) {
	p := NewPosition(Start)
	play(t, &p, mv("e2", "e4"), mv("d7", "d5"))

	played := p.Apply(mv("e4", "d5"))

	assert.Equal(t, byte('P'), played.Piece)
	assert.Equal(t, byte('p'), played.Taken)
	assert.Equal(t, byte('P'), piece(&p, "d5"))
}

func TestEnPassant(t *testing.T) {
	p := NewPosition([Size]string{
		"....k...",
		"...p....",
		"........",
		"....P...",
		"........",
		"........",
		"........",
		"....K...",
	})
	play(t, &p, mv("e1", "f1"), mv("d7", "d5"))

	require.True(t, p.Legal(mv("e5", "d6")))
	played := p.Apply(mv("e5", "d6"))

	assert.Equal(t, byte('p'), played.Taken)
	assert.Equal(t, byte('P'), piece(&p, "d6"))
	assert.Equal(t, byte(0), piece(&p, "d5"))
}

func TestEnPassantOnlyStraightAway(t *testing.T) {
	p := NewPosition([Size]string{
		"....k...",
		"...p....",
		"........",
		"....P...",
		"........",
		"........",
		"........",
		"....K...",
	})
	play(t, &p, mv("e1", "f1"), mv("d7", "d5"), mv("f1", "e1"), mv("e8", "f8"))

	assert.False(t, p.Legal(mv("e5", "d6")))
}

var castling = [Size]string{
	"r...k..r",
	"........",
	"........",
	"........",
	"........",
	"........",
	"........",
	"R...K..R",
}

func TestCastle(t *testing.T) {
	for _, tc := range []struct {
		name     string
		to, rook string
		rookHome string
	}{
		{"kingside", "g1", "f1", "h1"},
		{"queenside", "c1", "d1", "a1"},
	} {
		p := NewPosition(castling)

		played := p.Apply(mv("e1", tc.to))

		assert.True(t, played.Castled, tc.name)
		assert.Equal(t, byte('K'), piece(&p, tc.to), tc.name)
		assert.Equal(t, byte('R'), piece(&p, tc.rook), tc.name)
		assert.Equal(t, byte(0), piece(&p, tc.rookHome), tc.name)
	}
}

func TestNoCastleAfterKingMoved(t *testing.T) {
	p := NewPosition(castling)
	play(t, &p, mv("e1", "f1"), mv("e8", "f8"), mv("f1", "e1"), mv("f8", "e8"))

	assert.False(t, p.Legal(mv("e1", "g1")))
	assert.False(t, p.Legal(mv("e1", "c1")))
}

func TestNoCastleAfterRookMoved(t *testing.T) {
	p := NewPosition(castling)
	play(t, &p, mv("h1", "h2"), mv("e8", "f8"), mv("h2", "h1"), mv("f8", "e8"))

	assert.False(t, p.Legal(mv("e1", "g1")))
	assert.True(t, p.Legal(mv("e1", "c1")))
}

func TestNoCastleThroughCheck(t *testing.T) {
	p := NewPosition([Size]string{
		"....kr..",
		"........",
		"........",
		"........",
		"........",
		"........",
		"........",
		"R...K..R",
	})

	assert.False(t, p.Legal(mv("e1", "g1")))
	assert.True(t, p.Legal(mv("e1", "c1")))
}

func TestNoCastleOutOfCheck(t *testing.T) {
	p := NewPosition([Size]string{
		"....r..k",
		"........",
		"........",
		"........",
		"........",
		"........",
		"........",
		"R...K..R",
	})

	assert.False(t, p.Legal(mv("e1", "g1")))
	assert.False(t, p.Legal(mv("e1", "c1")))
}

func TestNoCastleWhenBlocked(t *testing.T) {
	p := NewPosition([Size]string{
		"....k...",
		"........",
		"........",
		"........",
		"........",
		"........",
		"........",
		"RN..K.NR",
	})

	assert.False(t, p.Legal(mv("e1", "g1")))
	assert.False(t, p.Legal(mv("e1", "c1")))
}

var promoting = [Size]string{
	"....k...",
	"P.......",
	"........",
	"........",
	"........",
	"........",
	"p.......",
	"....K...",
}

func TestPromoteToQueenByDefault(t *testing.T) {
	p := NewPosition(promoting)

	played := p.Apply(mv("a7", "a8"))

	assert.Equal(t, byte('Q'), played.Promoted)
	assert.Equal(t, byte('Q'), piece(&p, "a8"))
}

func TestUnderpromote(t *testing.T) {
	p := NewPosition(promoting)
	m := mv("a7", "a8")
	m.Promote = 'N'

	require.True(t, p.Legal(m))
	played := p.Apply(m)

	assert.Equal(t, byte('N'), played.Promoted)
	assert.Equal(t, byte('N'), piece(&p, "a8"))
}

func TestBlackPromotes(t *testing.T) {
	p := NewPosition(promoting)
	play(t, &p, mv("e1", "f1"))

	m := mv("a2", "a1")
	m.Promote = 'R'
	played := p.Apply(m)

	assert.Equal(t, byte('r'), played.Promoted)
	assert.Equal(t, byte('r'), piece(&p, "a1"))
}

func TestOutcomeOngoing(t *testing.T) {
	p := NewPosition(Start)

	reason, winner := p.Outcome()

	assert.Empty(t, reason)
	assert.Zero(t, winner)
}

func TestCheckmate(t *testing.T) {
	p := NewPosition(Start)
	play(t, &p, mv("f2", "f3"), mv("e7", "e5"), mv("g2", "g4"), mv("d8", "h4"))

	reason, winner := p.Outcome()

	assert.Equal(t, "checkmate", reason)
	assert.Equal(t, Black, winner)
}

func TestStalemate(t *testing.T) {
	p := NewPosition([Size]string{
		".......k",
		".....K..",
		"........",
		"......Q.",
		"........",
		"........",
		"........",
		"........",
	})
	play(t, &p, mv("g5", "g6"))

	reason, winner := p.Outcome()

	assert.Equal(t, "stalemate", reason)
	assert.Zero(t, winner)
}

func TestDeadPosition(t *testing.T) {
	p := NewPosition([Size]string{
		"....k...",
		"........",
		"........",
		"........",
		"........",
		"........",
		"........",
		"....K...",
	})

	reason, winner := p.Outcome()

	assert.Equal(t, "dead position", reason)
	assert.Zero(t, winner)
}

func TestInsufficient(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rank  string
		other string
		want  bool
	}{
		{"kings", "....K...", "....k...", true},
		{"bishop", "...BK...", "....k...", true},
		{"knight", "...NK...", "....k...", true},
		{"two knights", "..NNK...", "....k...", false},
		{"rook", "...RK...", "....k...", false},
		{"pawn", "...PK...", "....k...", false},
		{"bishops same colour", "..B.K...", "...bk...", true},
		{"bishops opposite colours", "...BK...", "...bk...", false},
		{"knight and bishop apart", "...NK...", "...bk...", false},
	} {
		p := NewPosition([Size]string{tc.other, "", "", "", "", "", "", tc.rank})
		assert.Equal(t, tc.want, insufficient(&p.pieces), tc.name)
	}
}

func TestThreefoldRepetition(t *testing.T) {
	p := NewPosition(Start)
	round := []Move{mv("g1", "f3"), mv("g8", "f6"), mv("f3", "g1"), mv("f6", "g8")}

	play(t, &p, round...)
	play(t, &p, round[:3]...)
	reason, _ := p.Outcome()
	require.Empty(t, reason)

	play(t, &p, round[3])
	reason, winner := p.Outcome()

	assert.Equal(t, "threefold repetition", reason)
	assert.Zero(t, winner)
}

func TestPawnMoveForgetsRepetitions(t *testing.T) {
	p := NewPosition(Start)
	play(t, &p, mv("e2", "e4"))

	assert.Len(t, p.seen, 1)
}

func TestFiftyMoveRule(t *testing.T) {
	p := NewPosition(Start)
	p.halfmoves = fiftyMoves - 1

	play(t, &p, mv("g1", "f3"))
	reason, winner := p.Outcome()

	assert.Equal(t, "fifty-move rule", reason)
	assert.Zero(t, winner)
}

func TestPawnMoveResetsHalfmoves(t *testing.T) {
	p := NewPosition(Start)
	p.halfmoves = 50

	play(t, &p, mv("e2", "e4"))

	assert.Zero(t, p.halfmoves)
}

func TestKeyCoversTurnCastlingAndPassant(t *testing.T) {
	a := NewPosition(castling)
	b := NewPosition(castling)
	assert.Equal(t, a.key(), b.key())

	b.turn = Black
	assert.NotEqual(t, a.key(), b.key())

	c := NewPosition(castling)
	c.moved[7][4] = true
	assert.NotEqual(t, a.key(), c.key())

	d := NewPosition(castling)
	d.passantCol = 3
	assert.NotEqual(t, a.key(), d.key())
}
