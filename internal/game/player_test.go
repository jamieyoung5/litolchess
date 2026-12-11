package game

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jamieyoung5/littolchess/internal/chess"
)

func TestHuman(t *testing.T) {
	assert.Equal(t, chess.Black, NewHuman(chess.Black).Side())

	var p Player = NewHuman(chess.White)
	_, isEngine := p.(Engine)
	assert.False(t, isEngine)
}
