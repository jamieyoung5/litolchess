package chess

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSideString(t *testing.T) {
	assert.Equal(t, "white", White.String())
	assert.Equal(t, "black", Black.String())
}

func TestParseSide(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Side
		ok   bool
	}{
		{"white", White, true},
		{"black", Black, true},
		{"", 0, false},
		{"White", 0, false},
	} {
		got, ok := ParseSide(tc.in)
		assert.Equal(t, tc.want, got, tc.in)
		assert.Equal(t, tc.ok, ok, tc.in)
	}
}

func TestParseSideReadsString(t *testing.T) {
	for _, side := range []Side{White, Black} {
		got, ok := ParseSide(side.String())
		assert.True(t, ok)
		assert.Equal(t, side, got)
	}
}

func TestOther(t *testing.T) {
	assert.Equal(t, Black, White.Other())
	assert.Equal(t, White, Black.Other())
}

func TestSideOf(t *testing.T) {
	for _, p := range []byte("KQRBNP") {
		assert.Equal(t, White, SideOf(p), string(p))
	}
	for _, p := range []byte("kqrbnp") {
		assert.Equal(t, Black, SideOf(p), string(p))
	}
}

func TestPieceOf(t *testing.T) {
	assert.Equal(t, byte('Q'), PieceOf(White, 'Q'))
	assert.Equal(t, byte('q'), PieceOf(Black, 'Q'))
	assert.Equal(t, byte('n'), PieceOf(Black, 'N'))
}

func TestPromotes(t *testing.T) {
	assert.True(t, Promotes('P', 0))
	assert.True(t, Promotes('p', Size-1))
	assert.False(t, Promotes('P', 1))
	assert.False(t, Promotes('Q', 0))
	assert.False(t, Promotes('k', Size-1))
}

func TestKind(t *testing.T) {
	assert.Equal(t, byte('P'), kind('p'))
	assert.Equal(t, byte('P'), kind('P'))
	assert.Equal(t, byte('K'), kind('k'))
}

func TestPromotionOf(t *testing.T) {
	assert.Equal(t, byte('Q'), promotionOf(Move{}))
	assert.Equal(t, byte('N'), promotionOf(Move{Promote: 'N'}))
}

func TestOnBoard(t *testing.T) {
	assert.True(t, onBoard(0, 0))
	assert.True(t, onBoard(Size-1, Size-1))
	assert.False(t, onBoard(-1, 0))
	assert.False(t, onBoard(0, Size))
}

func TestAbs(t *testing.T) {
	assert.Equal(t, 3, abs(-3))
	assert.Equal(t, 3, abs(3))
	assert.Equal(t, 0, abs(0))
}
