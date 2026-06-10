package ui

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/edjroz/defra-control/internal/model"
)

const narrowThreshold = 60

func visibleLen(s string) int { return utf8.RuneCountInString(s) }

func shortPeer(id string) string {
	r := []rune(id)
	if len(r) <= 10 {
		return id
	}
	return "…" + string(r[len(r)-8:])
}

func RenderTopology(width, height int, state model.State) string {
	if width < narrowThreshold {
		return renderVertical(width, state)
	}
	return renderStar(width, height, state)
}

func renderVertical(width int, state model.State) string {
	var b strings.Builder
	b.WriteString("self: ")
	b.WriteString(truncate(shortPeer(state.Identity.PeerID), width-6))
	b.WriteString("\n")
	if len(state.Peers) == 0 {
		b.WriteString("(no peers connected)\n")
		return b.String()
	}
	for _, id := range sortedPeerIDs(state.Peers) {
		b.WriteString(truncate("  ↔ "+shortPeer(id), width))
		b.WriteString("\n")
	}
	return b.String()
}

func renderStar(width, height int, state model.State) string {
	if height < 8 {
		height = 8
	}
	grid := newGrid(width, height)

	cx, cy := width/2, height/2
	selfLbl := "◆ " + shortPeer(state.Identity.PeerID)

	peers := sortedPeerIDs(state.Peers)
	if len(peers) == 0 {
		empty := "(no peers connected)"
		placeLabel(grid, cx-visibleLen(empty)/2, cy-1, empty)
		placeLabel(grid, cx-visibleLen(selfLbl)/2, cy+1, selfLbl)
		return gridToString(grid)
	}

	radiusX := float64(cx) - 12
	if radiusX < 6 {
		radiusX = 6
	}
	radiusY := float64(cy) - 2
	if radiusY < 3 {
		radiusY = 3
	}

	for i, p := range peers {
		angle := 2*math.Pi*float64(i)/float64(len(peers)) - math.Pi/2
		x := cx + int(math.Round(math.Cos(angle)*radiusX))
		y := cy + int(math.Round(math.Sin(angle)*radiusY))
		x = clamp(x, 0, width-1)
		y = clamp(y, 0, height-1)
		drawEdge(grid, cx, cy, x, y)
		lbl := shortPeer(p)
		placeLabel(grid, x-visibleLen(lbl)/2, y, lbl)
	}
	placeLabel(grid, cx-visibleLen(selfLbl)/2, cy, selfLbl)
	return gridToString(grid)
}

func newGrid(w, h int) [][]rune {
	g := make([][]rune, h)
	for i := range g {
		g[i] = make([]rune, w)
		for j := range g[i] {
			g[i][j] = ' '
		}
	}
	return g
}

func gridToString(grid [][]rune) string {
	var b strings.Builder
	for _, row := range grid {
		b.WriteString(strings.TrimRight(string(row), " "))
		b.WriteString("\n")
	}
	return b.String()
}

func placeLabel(grid [][]rune, x, y int, label string) {
	if y < 0 || y >= len(grid) {
		return
	}
	row := grid[y]
	for i, r := range label {
		col := x + i
		if col < 0 || col >= len(row) {
			continue
		}
		_ = r
	}
	// second loop with actual rune iteration so multi-byte labels still map 1:1
	col := x
	for _, r := range label {
		if col >= 0 && col < len(row) {
			row[col] = r
		}
		col++
	}
}

func drawEdge(grid [][]rune, x0, y0, x1, y1 int) {
	dx := x1 - x0
	dy := y1 - y0
	steps := int(math.Max(math.Abs(float64(dx)), math.Abs(float64(dy))))
	if steps == 0 {
		return
	}
	stepX := float64(dx) / float64(steps)
	stepY := float64(dy) / float64(steps)
	edgeRune := edgeChar(dx, dy)
	// skip the first and last cells so we don't trample the node labels
	for i := 2; i < steps-1; i++ {
		x := x0 + int(math.Round(float64(i)*stepX))
		y := y0 + int(math.Round(float64(i)*stepY))
		if y < 0 || y >= len(grid) || x < 0 || x >= len(grid[0]) {
			continue
		}
		if grid[y][x] == ' ' {
			grid[y][x] = edgeRune
		}
	}
}

func edgeChar(dx, dy int) rune {
	ax := absInt(dx)
	ay := absInt(dy)
	switch {
	case ay*3 < ax: // mostly horizontal
		return '─'
	case ax*3 < ay: // mostly vertical
		return '│'
	case (dx > 0) == (dy > 0): // same-sign slope
		return '╲'
	default:
		return '╱'
	}
}

func sortedPeerIDs(peers map[string]model.PeerView) []string {
	ids := make([]string, 0, len(peers))
	for id := range peers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
