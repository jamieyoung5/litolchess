package client

import (
	"errors"
	"testing"
	"time"

	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/widgets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

func TestTimeControlName(t *testing.T) {
	assert.Equal(t, "no timer", timeControlName(0))
	assert.Equal(t, "3 min", timeControlName(3*time.Minute))
	assert.Equal(t, "10 min", timeControlName(10*time.Minute))
}

func TestValueOf(t *testing.T) {
	in := widgets.NewInput("sam", 10)
	assert.Equal(t, "sam", valueOf(in))

	in.Value = "ann"
	assert.Equal(t, "ann", valueOf(in))
}

func TestQuit(t *testing.T) {
	assert.Equal(t, "Quit", quit(nil, key('q')).String())
	assert.Equal(t, "Stay", quit(nil, key('x')).String())
	assert.Equal(t, "Stay", quit(nil, enter).String())
}

func TestBack(t *testing.T) {
	assert.Equal(t, "Close", back(nil, key('b')).String())
	assert.Equal(t, "Quit", back(nil, key('q')).String())
	assert.Equal(t, "Stay", back(nil, key('x')).String())
}

func TestTimeMenu(t *testing.T) {
	for i, want := range timeControls {
		var got time.Duration
		s := timeMenu("title", "help", func(limit time.Duration) stgui.Action {
			got = limit
			return stgui.Close()
		})

		s.Cursor.MoveTo(i, 0)
		assert.Equal(t, "Close", s.Cursor.Select(enter).String())
		assert.Equal(t, want, got)
	}
}

func TestTimeMenuShowsChoices(t *testing.T) {
	s := timeMenu("pick one", "enter: go", nil)

	out := s.Render()
	assert.Contains(t, out, "pick one")
	assert.Contains(t, out, "enter: go")
	for _, limit := range timeControls {
		assert.Contains(t, out, timeControlName(limit))
	}
	assert.Equal(t, "Close", s.Cursor.Select(key('b')).String())
}

func TestLocalMenu(t *testing.T) {
	var got time.Duration = -1
	s := localMenu(func(limit time.Duration) stgui.Action {
		got = limit
		return stgui.Stay()
	})

	s.Cursor.MoveTo(1, 0)
	s.Cursor.Select(enter)

	assert.Equal(t, timeControls[1], got)
}

func TestMenu(t *testing.T) {
	s := menu(nil, func() *stgui.Screen { return onlineMenu("", nil, nil) })

	assert.Equal(t, "Push", s.Cursor.Select(enter).String())
	s.Cursor.MoveTo(1, 0)
	assert.Equal(t, "Push", s.Cursor.Select(enter).String())
	assert.Equal(t, "Quit", s.Cursor.Select(key('q')).String())
}

func TestOnlineMenuJoinsWithPlaceholders(t *testing.T) {
	var addr, name string
	s := onlineMenu("#aaaa", nil, func(a, n string) (stgui.Action, error) {
		addr, name = a, n
		return stgui.Close(), nil
	})

	s.Cursor.MoveTo(3, 0)
	assert.Equal(t, "Close", s.Cursor.Select(enter).String())

	assert.Equal(t, "127.0.0.1:8080", addr)
	assert.Equal(t, "sam", name)
}

func TestOnlineMenuJoinsWithTyped(t *testing.T) {
	var addr, name string
	s := onlineMenu("#aaaa", nil, func(a, n string) (stgui.Action, error) {
		addr, name = a, n
		return stgui.Close(), nil
	})

	s.Cursor.MoveTo(1, 0)
	for _, r := range "99" {
		s.Cursor.Select(key(r))
	}
	s.Cursor.MoveTo(2, 0)
	for _, r := range "ann" {
		s.Cursor.Select(key(r))
	}
	s.Cursor.MoveTo(3, 0)
	s.Cursor.Select(enter)

	assert.Equal(t, "127.0.0.1:99", addr)
	assert.Equal(t, "ann", name)
}

func TestOnlineMenuShowsJoinError(t *testing.T) {
	s := onlineMenu("#aaaa", nil, func(string, string) (stgui.Action, error) {
		return stgui.Stay(), errors.New("couldn't reach it")
	})

	s.Cursor.MoveTo(3, 0)
	assert.Equal(t, "Stay", s.Cursor.Select(enter).String())
	assert.Contains(t, s.Render(), "couldn't reach it")
}

func TestOnlineMenuShowsTag(t *testing.T) {
	out := onlineMenu("#aaaa", nil, nil).Render()

	assert.Contains(t, out, "#aaaa")
	assert.NotContains(t, out, "servers")
}

func TestOnlineMenuPicksServer(t *testing.T) {
	var addr string
	s := onlineMenu("", []string{"chess.example:9000", "nonsense", "[::1]:8080"}, func(a, _ string) (stgui.Action, error) {
		addr = a
		return stgui.Close(), nil
	})
	assert.Contains(t, s.Render(), "servers")
	assert.NotContains(t, s.Render(), "nonsense")

	for i, want := range []string{"chess.example:9000", "[::1]:8080"} {
		s.Cursor.MoveTo(4+i, 0)
		assert.Equal(t, "Stay", s.Cursor.Select(enter).String())
		assert.Equal(t, 2, s.Cursor.Row, "on to the name")

		s.Cursor.MoveTo(3, 0)
		s.Cursor.Select(enter)
		assert.Equal(t, want, addr)
	}
}

func TestChangedMenu(t *testing.T) {
	lobby := stgui.NewScreen(nil)
	var err error
	s := changedMenu("a:1", func() (stgui.Action, error) {
		return stgui.Push(lobby), err
	})

	assert.Contains(t, s.Render(), "a:1 isn't the same server as last time")
	assert.Equal(t, "Close", s.Cursor.Select(enter).String(), "enter alone goes back")

	s.Cursor.MoveTo(1, 0)
	action := s.Cursor.Select(enter)
	assert.Equal(t, "Replace", action.String())
	assert.Same(t, lobby, action.Screen())

	err = errors.New("couldn't reach a:1")
	assert.Equal(t, "Stay", s.Cursor.Select(enter).String())
	assert.Contains(t, s.Render(), "couldn't reach a:1")
}

func TestPromotionMenu(t *testing.T) {
	for i, want := range []byte{'Q', 'R', 'B', 'N'} {
		var got byte
		s := promotionMenu(chess.Black, func(piece byte) stgui.Action {
			got = piece
			return stgui.Close()
		})

		require.Contains(t, s.Render(), glyph(chess.PieceOf(chess.Black, want)))

		s.Cursor.MoveTo(0, i)
		assert.Equal(t, "Close", s.Cursor.Select(enter).String())
		assert.Equal(t, want, got)
	}
}
