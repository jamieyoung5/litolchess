package game

import (
	"fmt"
	"net"
	"time"

	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/widgets"
)

// timeControls are the games on offer, in menu order. A zero limit is untimed.
var timeControls = []time.Duration{
	0,
	3 * time.Minute,
	5 * time.Minute,
	10 * time.Minute,
}

// menu is the opening screen. The user can choose between local play,
// or to join a server.
func menu(start func(limit time.Duration) stgui.Action, join func(addr, name string) (stgui.Action, error)) *stgui.Screen {
	rows := [][]any{
		{widgets.NewActionButton("local play", func() stgui.Action {
			return stgui.Push(localMenu(start))
		})},
		{widgets.NewActionButton("join a server", func() stgui.Action {
			return stgui.Push(onlineMenu(join))
		})},
	}

	// Without a style of its own the grid falls back to stgui's own highlight,
	// which is the one bit of colour in the whole game.
	options := widgets.NewContainer(stgui.NewGrid(rows, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(quit)

	return stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("littolchess")),
		stgui.Row(options),
		stgui.Row(widgets.NewLabel("q: quit")),
	)
}

// onlineMenu asks for a server and a name. An empty field uses its placeholder.
// A join error is shown under the form.
func onlineMenu(join func(addr, name string) (stgui.Action, error)) *stgui.Screen {
	host := widgets.NewInput("127.0.0.1", 32)
	port := widgets.NewInput("8080", 5)
	name := widgets.NewInput("sam", 24)
	status := widgets.NewLabel("")

	connect := widgets.NewActionButton("connect", func() stgui.Action {
		action, err := join(net.JoinHostPort(valueOf(host), valueOf(port)), valueOf(name))
		if err != nil {
			status.Text = err.Error()
			return stgui.Stay()
		}

		status.Text = ""
		return action
	})

	// The labels sit outside the grid so the cursor only lands on fields.
	labels := widgets.NewLabel("address\nport\nname")
	// Typing q in a field types it, so q only quits from the button.
	fields := widgets.NewContainer(stgui.NewGrid([][]any{
		{host}, {port}, {name}, {connect},
	}, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(quit)

	return stgui.NewScreen(fields.Focus(0, 0),
		stgui.Row(widgets.NewLabel("littolchess")),
		stgui.Row(labels, fields),
		stgui.Row(status),
		stgui.Row(widgets.NewLabel("enter: connect   ctrl-c: quit")),
	)
}

// lobby is where you wait once connected. It returns the users label so the
// connection can keep it current. Leaving hangs up.
func lobby(name string, leave func()) (*stgui.Screen, *widgets.Label) {
	users := widgets.NewLabel("")

	options := widgets.NewContainer(stgui.NewGrid([][]any{
		{widgets.NewActionButton("leave", func() stgui.Action {
			leave()
			return stgui.Close()
		})},
	}, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(quit)

	screen := stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("littolchess")),
		stgui.Row(widgets.NewLabel("connected as "+name)),
		stgui.Row(widgets.NewLabel("online:")),
		stgui.Row(users),
		stgui.Row(options),
		stgui.Row(widgets.NewLabel("q: quit")),
	)

	return screen, users
}

func valueOf(input *widgets.Input) string {
	if input.Value == "" {
		return input.Placeholder
	}

	return input.Value
}

// localMenu is the configuration screen for local play.
func localMenu(start func(limit time.Duration) stgui.Action) *stgui.Screen {
	rows := make([][]any, len(timeControls))
	for i, limit := range timeControls {
		rows[i] = []any{widgets.NewActionButton(timeControlName(limit), func() stgui.Action {
			return start(limit)
		})}
	}

	// Without a style of its own the grid falls back to stgui's own highlight,
	// which is the one bit of colour in the whole game.
	options := widgets.NewContainer(stgui.NewGrid(rows, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(quit)

	return stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("littolchess")),
		stgui.Row(options),
		stgui.Row(widgets.NewLabel("enter: start   q: quit")),
	)
}

// promotionMenu asks what a pawn on the far rank becomes.
func promotionMenu(side Side, choose func(piece byte) stgui.Action) *stgui.Screen {
	kinds := []byte{'Q', 'R', 'B', 'N'}

	row := make([]any, len(kinds))
	for i, k := range kinds {
		row[i] = widgets.NewActionButton(glyph(pieceOf(side, k)), func() stgui.Action {
			return choose(k)
		})
	}

	options := widgets.NewContainer(stgui.NewGrid([][]any{row}, &stgui.GridStyle{
		VerticalDivider: " ",
		SelectedStyle:   stgui.StyleReverse,
	})).OnKey(quit)

	return stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("promote to")),
		stgui.Row(options),
	)
}

// quit handles keys the menus don't use. q quits.
func quit(_ *stgui.Cursor, input stgui.Input) stgui.Action {
	if r, ok := input.Rune(); ok && r == 'q' {
		return stgui.Quit()
	}

	return stgui.Stay()
}

func timeControlName(limit time.Duration) string {
	if limit == 0 {
		return "no timer"
	}

	return fmt.Sprintf("%d min", int(limit.Minutes()))
}
