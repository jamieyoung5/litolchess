package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

func TestClockOn(t *testing.T) {
	var none *Clock
	assert.False(t, none.On())
	assert.False(t, NewClock(0).On())
	assert.True(t, NewClock(time.Minute).On())
}

func TestClockTick(t *testing.T) {
	c := NewClock(time.Minute)

	assert.True(t, c.Tick(chess.White, 20*time.Second))
	assert.Equal(t, 40*time.Second, c.Left(chess.White))
	assert.Equal(t, time.Minute, c.Left(chess.Black))

	assert.False(t, c.Tick(chess.Black, 2*time.Minute))
	assert.Zero(t, c.Left(chess.Black))
}

func TestClockText(t *testing.T) {
	assert.Equal(t, "0:00", clockText(0))
	assert.Equal(t, "0:09", clockText(9*time.Second))
	assert.Equal(t, "4:07", clockText(4*time.Minute+7*time.Second+500*time.Millisecond))
	assert.Equal(t, "60:00", clockText(time.Hour))
}
