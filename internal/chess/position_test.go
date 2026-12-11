package chess

import "testing"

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
