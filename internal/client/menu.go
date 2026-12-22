package client

import (
	"fmt"
	"net"
	"time"

	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/litolchess/internal/chess"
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
func menu(start func(limit time.Duration) stgui.Action, online func() *stgui.Screen) *stgui.Screen {
	rows := [][]any{
		{widgets.NewActionButton("local play", func() stgui.Action {
			return stgui.Push(localMenu(start))
		})},
		{widgets.NewActionButton("join a server", func() stgui.Action {
			return stgui.Push(online())
		})},
	}

	// Without a style of its own the grid falls back to stgui's own highlight,
	// which is the one bit of colour in the whole game.
	options := widgets.NewContainer(stgui.NewGrid(rows, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(quit)

	return stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel("litolchess")),
		stgui.Row(options),
		stgui.Row(widgets.NewLabel("q: quit")),
	)
}

// onlineMenu asks for a server and a name. An empty field uses its placeholder.
// Picking one of servers fills in its address. tag is shown next to the name,
// and a join error under the form.
func onlineMenu(tag string, servers []string, join func(addr, name string) (stgui.Action, error)) *stgui.Screen {
	host := widgets.NewInput("127.0.0.1", 24)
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
	rows := [][]any{{host}, {port}, {name}, {connect}}

	var cursor *stgui.Cursor
	for _, addr := range servers {
		h, p, err := net.SplitHostPort(addr)
		if err != nil {
			continue
		}

		rows = append(rows, []any{widgets.NewActionButton(addr, func() stgui.Action {
			host.Value, port.Value = h, p
			cursor.MoveTo(2, 0)
			return stgui.Stay()
		})})
	}
	if len(rows) > 4 {
		labels.Text += "\n\nservers"
	}

	// Typing q in a field types it, so q only quits from a button.
	fields := widgets.NewContainer(stgui.NewGrid(rows, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(quit)
	cursor = fields.Focus(0, 0)

	return stgui.NewScreen(cursor,
		stgui.Row(widgets.NewLabel("litolchess")),
		stgui.Row(labels, fields, widgets.NewLabel("\n\n"+tag)),
		stgui.Row(status),
		stgui.Row(widgets.NewLabel("enter: connect   ctrl-c: quit")),
	)
}

// changedMenu warns that the server at addr isn't the one we joined before.
// join joins it anyway.
func changedMenu(addr string, join func() (stgui.Action, error)) *stgui.Screen {
	status := widgets.NewLabel("")
	rows := [][]any{
		{widgets.NewQuitButton("go back")},
		{widgets.NewActionButton("join anyway", func() stgui.Action {
			action, err := join()
			if err != nil {
				status.Text = err.Error()
				return stgui.Stay()
			}

			return stgui.Replace(action.Screen())
		})},
	}

	options := widgets.NewContainer(stgui.NewGrid(rows, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(back)

	return stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel(addr+" isn't the same server as last time")),
		stgui.Row(widgets.NewLabel("either it was reset or it's an impostor")),
		stgui.Row(options),
		stgui.Row(status),
		stgui.Row(widgets.NewLabel("enter: choose   b: back   q: quit")),
	)
}

func valueOf(input *widgets.Input) string {
	if input.Value == "" {
		return input.Placeholder
	}

	return input.Value
}

// localMenu is the configuration screen for local play.
func localMenu(start func(limit time.Duration) stgui.Action) *stgui.Screen {
	return timeMenu("litolchess", "enter: start   b: back   q: quit", start)
}

// timeMenu asks for a time control. b goes back.
func timeMenu(title, help string, choose func(limit time.Duration) stgui.Action) *stgui.Screen {
	rows := make([][]any, len(timeControls))
	for i, limit := range timeControls {
		rows[i] = []any{widgets.NewActionButton(timeControlName(limit), func() stgui.Action {
			return choose(limit)
		})}
	}

	// Without a style of its own the grid falls back to stgui's own highlight,
	// which is the one bit of colour in the whole game.
	options := widgets.NewContainer(stgui.NewGrid(rows, &stgui.GridStyle{
		SelectedStyle: stgui.StyleReverse,
	})).OnKey(back)

	return stgui.NewScreen(options.Focus(0, 0),
		stgui.Row(widgets.NewLabel(title)),
		stgui.Row(options),
		stgui.Row(widgets.NewLabel(help)),
	)
}

// promotionMenu asks what a pawn on the far rank becomes.
func promotionMenu(side chess.Side, choose func(piece byte) stgui.Action) *stgui.Screen {
	kinds := []byte{'Q', 'R', 'B', 'N'}

	row := make([]any, len(kinds))
	for i, k := range kinds {
		row[i] = widgets.NewActionButton(glyph(chess.PieceOf(side, k)), func() stgui.Action {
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

// back is quit, plus b to go back a screen.
func back(cursor *stgui.Cursor, input stgui.Input) stgui.Action {
	if r, ok := input.Rune(); ok && r == 'b' {
		return stgui.Close()
	}

	return quit(cursor, input)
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
