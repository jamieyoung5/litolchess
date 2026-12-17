package client

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jamieyoung5/stgui"
	"github.com/jamieyoung5/stgui/widgets"

	"github.com/jamieyoung5/litolchess/internal/chess"
)

const (
	size = chess.Size

	// The cursor starts on e2.
	startRow, startCol = size - 2, 4

	reset = "\033[0m"

	// A middle dot is Latin-1, so it draws anywhere the pieces do.
	dot = "\u00b7"
)

// squareSizes are the shapes a square can be drawn at, smallest first: columns
// then rows. Three columns is the floor, since the selector needs a bracket
// either side of the piece. Widths are odd so the piece centres exactly, and
// roughly twice the height because a terminal cell is about twice as tall as
// it is wide.
var squareSizes = [][2]int{{3, 1}, {5, 2}, {7, 3}, {9, 4}}

// Dark squares invert whatever the terminal already draws with, so the board
// suits any colour scheme and needs no palette of its own.
const (
	styleDarkSquare = stgui.StyleReverse
	styleCoord      = stgui.StyleDim

	// The selector is drawn as brackets, so this only has to thicken them.
	// It must be non-empty or the grid falls back to its own highlight.
	styleCursor = stgui.StyleBold
)

// Outlined pieces are white and filled pieces are black
var glyphs = map[byte]rune{
	'K': '♔', 'Q': '♕', 'R': '♖', 'B': '♗', 'N': '♘', 'P': '♙',
	'k': '♚', 'q': '♛', 'r': '♜', 'b': '♝', 'n': '♞', 'p': '♟',
}

const localHelp = "enter: pick up   u: undo   d: draw\nr: resign   +/-: size   q: quit"

type Board struct {
	grid   *stgui.Grid
	pos    chess.Position
	status *widgets.Label
	help   *widgets.Label

	// flipped turns the board round, for black.
	flipped bool

	clock *Clock

	// over is set once the game is decided. winner only means anything then,
	// and not when drawn is set.
	over   bool
	drawn  bool
	winner chess.Side

	// offer is the side with a draw on the table, zero when there isn't one.
	offer chess.Side

	// history is the positions a move can be taken back to.
	history []snapshot

	// automatic reports whether a side plays itself, so undo knows to step
	// back past its reply. Nil means both sides are played by hand.
	automatic func(chess.Side) bool

	// action is the last thing that happened, kept so a clock tick can redraw
	// the status without losing it.
	action string

	// holding is zero when nothing is picked up; legal is where it can go.
	holding          byte
	fromRow, fromCol int
	legal            []chess.Move

	curRow, curCol int

	// size indexes squareSizes.
	size int

	// onMove runs after a completed move, so the game can let an engine answer.
	onMove func()

	// online is set when the game is played on a server.
	online *online
}

func NewBoard(startingPos [size]string, clock *Clock) *Board {
	w := squareSizes[0][0]

	style := &stgui.GridStyle{
		NoValue:       strings.Repeat(" ", w),
		MinCellWidth:  w,
		SelectedStyle: styleCursor,
	}

	b := &Board{
		grid:   stgui.NewEmptyGrid(size, size, style),
		pos:    chess.NewPosition(startingPos),
		status: widgets.NewLabel(""),
		help:   widgets.NewLabel(localHelp),
		clock:  clock,
		curRow: startRow,
		curCol: startCol,
	}

	b.setStatus("")
	b.draw()

	return b
}

// Screen is the board ready to be shown.
func (b *Board) Screen() *stgui.Screen {
	container := widgets.NewContainer(b.grid).OnKey(b.onKey)
	board := view{Container: container, board: b}

	cursor := stgui.NewCursor(board, b.grid, b.curRow, b.curCol)

	if b.online != nil {
		return stgui.NewScreen(cursor,
			stgui.Row(b.online.header),
			stgui.Row(board),
			stgui.Row(b.status),
			stgui.Row(b.online.notice),
			stgui.Row(b.help),
		)
	}

	return stgui.NewScreen(cursor,
		stgui.Row(board),
		stgui.Row(b.status),
		stgui.Row(b.help),
	)
}

// orient turns a square on the screen into the square on the board, and back.
func (b *Board) orient(row, col int) (int, int) {
	if b.flipped {
		return size - 1 - row, size - 1 - col
	}

	return row, col
}

func (b *Board) draw() {
	b.grid.Each(func(row, col int, cell *stgui.Cell) {
		r, c := b.orient(row, col)
		piece := b.pos.Piece(r, c)

		// A piece in hand is off the board until it's put down, which marks
		// where it came from without a second style.
		if b.holding != 0 && r == b.fromRow && c == b.fromCol {
			piece = 0
		}

		w, h := b.square()

		b.grid.Set(row, col, squareText(piece,
			canReach(b.legal, r, c),
			row == b.curRow && col == b.curCol, w, h))

		cell.Style = ""
		if (row+col)%2 == 1 {
			cell.Style = styleDarkSquare
		}
	})
}

func (b *Board) onKey(cursor *stgui.Cursor, input stgui.Input) stgui.Action {
	if key, ok := input.Rune(); ok {
		if b.online != nil {
			if action, ok := b.onlineKey(key); ok {
				return action
			}
		}

		switch key {
		case 'q':
			return stgui.Quit()
		case 'u':
			b.Undo()
		case 'd':
			b.proposeDraw()
		case 'r':
			b.resign()
		case '+', '=':
			b.Resize(1)
		case '-', '_':
			b.Resize(-1)
		}

		return stgui.Stay()
	}

	if !input.Is(stgui.ControlSelect) {
		return stgui.Stay()
	}

	// Nothing left to play, so enter goes back to the menu.
	if b.over {
		return stgui.Close()
	}

	row, col := b.orient(cursor.Row, cursor.Col)

	switch {
	case !b.ourTurn():
		b.setStatus("waiting for your opponent")

	case b.holding == 0:
		piece := b.pos.Piece(row, col)

		switch {
		case piece == 0:
			b.setStatus(fmt.Sprintf("%s is empty", square(row, col)))
		case chess.SideOf(piece) != b.pos.Turn():
			b.setStatus(fmt.Sprintf("%s is %s's", square(row, col), chess.SideOf(piece)))
		default:
			legal := b.pos.Moves(row, col)
			if len(legal) == 0 {
				b.setStatus(fmt.Sprintf("%s on %s has nowhere to go", glyph(piece), square(row, col)))
				break
			}

			b.holding = piece
			b.fromRow, b.fromCol = row, col
			b.legal = legal
			b.setStatus(fmt.Sprintf("holding %s from %s", glyph(piece), square(row, col)))
		}

	case row == b.fromRow && col == b.fromCol:
		b.setStatus(fmt.Sprintf("put %s back on %s", glyph(b.holding), square(row, col)))
		b.holding = 0
		b.legal = nil

	default:
		if !canReach(b.legal, row, col) {
			b.setStatus(fmt.Sprintf("%s can't go to %s", glyph(b.holding), square(row, col)))
			break
		}

		m := chess.Move{FromRow: b.fromRow, FromCol: b.fromCol, ToRow: row, ToCol: col}

		// A pawn reaching the far rank gets a say in what it becomes.
		if chess.Promotes(b.holding, row) {
			return stgui.Push(promotionMenu(chess.SideOf(b.holding), func(piece byte) stgui.Action {
				m.Promote = piece
				b.play(m)

				return stgui.Close()
			}))
		}

		b.play(m)
	}

	return stgui.Stay()
}

// play makes a move and lets the game answer it.
func (b *Board) play(m chess.Move) {
	b.holding = 0
	b.legal = nil

	if b.online != nil {
		b.online.move(m)
		b.setStatus("waiting for the server")
		return
	}

	b.Apply(m)

	if b.onMove != nil {
		b.onMove()
	}
}

// Turn is the side to move.
func (b *Board) Turn() chess.Side {
	return b.pos.Turn()
}

// Piece is what stands on a square, or zero if nothing does. Squares off the
// board are empty, so an engine can look at a neighbour without checking first.
func (b *Board) Piece(row, col int) byte {
	return b.pos.Piece(row, col)
}

// Apply moves a piece and passes the turn. It asks no questions: whether the
// move is legal is not the board's business.
func (b *Board) Apply(m chess.Move) {
	b.save()

	played := b.pos.Apply(m)

	// Moving is how the side that was asked turns a draw down.
	if b.offer == b.pos.Turn() {
		b.offer = 0
	}

	text := moveText(played, m)
	b.describe(text)
	b.setStatus(text)
	b.finish()
	b.draw()
}

// moveText is what just happened, as a line for the status.
func moveText(p chess.Played, m chess.Move) string {
	piece, taken, promoted := p.Piece, p.Taken, p.Promoted

	if p.Castled {
		side := "kingside"
		if m.ToCol < m.FromCol {
			side = "queenside"
		}

		return fmt.Sprintf("%s castles %s", glyph(piece), side)
	}

	to := square(m.ToRow, m.ToCol)

	switch {
	case taken != 0 && promoted != 0:
		return fmt.Sprintf("%s takes %s on %s, becomes %s", glyph(piece), glyph(taken), to, glyph(promoted))
	case promoted != 0:
		return fmt.Sprintf("%s to %s, becomes %s", glyph(piece), to, glyph(promoted))
	case taken != 0:
		return fmt.Sprintf("%s takes %s on %s", glyph(piece), glyph(taken), to)
	}

	return fmt.Sprintf("%s to %s", glyph(piece), to)
}

// finish ends the game if the position says it's over.
func (b *Board) finish() {
	if reason, winner := b.pos.Outcome(); reason != "" {
		b.winner = winner
		b.conclude(reason)
	}
}

// conclude ends the game, keeping the move that did it. Anything but a win by
// the side that just moved is a draw.
func (b *Board) conclude(outcome string) {
	b.over = true
	b.drawn = b.winner == 0

	// Keep the move that ended it, rather than replacing it.
	if b.action != "" {
		outcome = b.action + ", " + outcome
	}

	b.setStatus(outcome)
}

// end stops the game with a line of its own, rather than one tacked onto
// whatever move came last.
func (b *Board) end(outcome string) {
	b.action = ""
	b.conclude(outcome)
}

// Tick takes d off the clock of the side to move, and ends the game if that
// runs them out.
func (b *Board) Tick(d time.Duration) {
	if b.over || !b.clock.On() {
		return
	}

	turn := b.pos.Turn()
	if !b.clock.Tick(turn, d) {
		// Online, the server says when time is up.
		if b.online != nil {
			b.refresh()
			return
		}

		b.over = true
		b.winner = turn.Other()
		b.setStatus(turn.String() + " ran out of time")

		return
	}

	b.refresh()
}

// setStatus shows what just happened and redraws the rest of the status with it.
func (b *Board) setStatus(action string) {
	b.action = action
	b.refresh()
}

// refresh rewrites the status: the clocks, what just happened, then whose turn
// it is. A Label splits on newlines, so they sit together with no gap.
func (b *Board) refresh() {
	lines := make([]string, 0, 3)

	if b.clock.On() {
		lines = append(lines, b.sideClock(chess.White)+"   "+b.sideClock(chess.Black))
	}

	if b.action != "" {
		lines = append(lines, b.action)
	}

	switch {
	case b.over && b.drawn:
		lines = append(lines, "draw")
	case b.over:
		lines = append(lines, b.winner.String()+" wins")
	case b.pos.InCheck(b.pos.Turn()):
		lines = append(lines, b.pos.Turn().String()+" to move, in check")
	default:
		lines = append(lines, b.pos.Turn().String()+" to move")
	}

	b.status.Text = strings.Join(lines, "\n")
}

// sideClock is one side's time, bracketed like the cursor when it is running.
func (b *Board) sideClock(side chess.Side) string {
	text := glyph(king(side)) + " " + clockText(b.clock.Left(side))

	if !b.over && b.pos.Turn() == side {
		return "[" + text + "]"
	}

	return " " + text + " "
}

// king is the piece that labels a side's clock.
func king(side chess.Side) byte {
	if side == chess.White {
		return 'K'
	}

	return 'k'
}

// view is the board as a screen row: coordinates around the grid, and a redraw
// after every key so the selector keeps up with the cursor.
type view struct {
	*widgets.Container

	board *Board
}

func (v view) Select(cursor *stgui.Cursor, input stgui.Input) stgui.Action {
	action := v.Container.Select(cursor, input)

	v.board.curRow, v.board.curCol = cursor.Row, cursor.Col
	v.board.draw()

	return action
}

// RenderLines puts rank digits down the left and file letters along the bottom.
// They go on here rather than in the grid, so the cursor has only squares to
// walk.
func (v view) RenderLines() []string {
	w, h := v.board.square()

	ranks := v.Grid.RenderLines()
	out := make([]string, 0, len(ranks)+1)

	for i, rank := range ranks {
		// The digit goes on the line the pieces of that rank sit on.
		label := " "
		if i%h == (h-1)/2 {
			row, _ := v.board.orient(i/h, 0)
			label = strconv.Itoa(size - row)
		}

		out = append(out, styleCoord+label+reset+rank)
	}

	return append(out, v.board.filesLine(w))
}

// filesLine is the letters along the bottom, each under the middle of its
// column rather than a column off it.
func (b *Board) filesLine(w int) string {
	var sb strings.Builder
	sb.WriteString(styleCoord)

	for col := range size {
		// One column for the rank digit, then the middle of this square.
		for sb.Len()-len(styleCoord) < 1+col*w+(w-1)/2 {
			sb.WriteByte(' ')
		}

		_, file := b.orient(0, col)
		sb.WriteByte(byte('a' + file))
	}

	sb.WriteString(reset)

	return sb.String()
}

// CellAt shifts a click past the rank digits down the left, so a square is hit
// where it looks like it is.
func (v view) CellAt(col, row int) (int, int, bool) {
	return v.Grid.CellAt(col-1, row)
}

func (v view) Render() string {
	return strings.Join(v.RenderLines(), "\n")
}

// square is how big one square is drawn: columns then rows.
func (b *Board) square() (int, int) {
	return squareSizes[b.size][0], squareSizes[b.size][1]
}

// Resize draws the board a step bigger or smaller, stopping at the ends.
func (b *Board) Resize(step int) {
	next := b.size + step
	if next < 0 || next >= len(squareSizes) {
		return
	}

	b.size = next

	w, _ := b.square()
	b.grid.Style.MinCellWidth = w
	b.grid.Style.NoValue = strings.Repeat(" ", w)

	b.draw()
}

// squareText is one square, h lines of w columns, with whatever stands on it
// centred. A dot stands in for a square the held piece could move to, brackets
// mark the cursor, and round brackets a piece that can be taken.
func squareText(piece byte, target, cursor bool, w, h int) string {
	glyph := " "
	switch {
	case piece != 0:
		glyph = string(glyphs[piece])
	case target:
		glyph = dot
	}

	middle := " " + glyph + " "
	switch {
	case cursor:
		middle = "[" + glyph + "]"
	case target && piece != 0:
		middle = "(" + glyph + ")"
	}

	// The middle is always three wide, so centre it in the square.
	left := (w - 3) / 2
	line := strings.Repeat(" ", left) + middle + strings.Repeat(" ", w-3-left)

	if h == 1 {
		return line
	}

	lines := make([]string, h)
	for i := range lines {
		lines[i] = strings.Repeat(" ", w)
	}
	lines[(h-1)/2] = line

	return strings.Join(lines, "\n")
}

// canReach reports whether one of moves ends on a square.
func canReach(moves []chess.Move, row, col int) bool {
	for _, m := range moves {
		if m.ToRow == row && m.ToCol == col {
			return true
		}
	}

	return false
}

// glyph is the piece as it's drawn, for the status line.
func glyph(piece byte) string {
	return string(glyphs[piece])
}

// square as a chess player would write it, "e4".
func square(row, col int) string {
	return fmt.Sprintf("%c%d", 'a'+col, size-row)
}
