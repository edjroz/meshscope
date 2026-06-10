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
	// N=1 (just the local endpoint, or one endpoint period): keep the v0.0.1
	// single-star renderer — it is the regression baseline.
	if len(state.Endpoints) <= 1 {
		return renderStar(width, height, state)
	}
	return renderMultiHub(width, height, state)
}

func renderVertical(width int, state model.State) string {
	var b strings.Builder
	b.WriteString("self: ")
	b.WriteString(truncate(shortPeer(state.LocalIdentity().PeerID), width-6))
	b.WriteString("\n")
	peers := state.Peers[model.LocalEndpoint]
	if len(peers) == 0 {
		b.WriteString("(no peers connected)\n")
		return b.String()
	}
	for _, id := range sortedPeerIDs(peers) {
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
	selfLbl := "◆ " + shortPeer(state.LocalIdentity().PeerID)

	peers := sortedPeerIDs(state.Peers[model.LocalEndpoint])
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

// renderMultiHub draws N hubs (one per endpoint) on a regular N-gon and
// places each peer at the centroid of the endpoints that see it. Peers
// observed by multiple hubs gravitate to the canvas centre; single-endpoint
// peers cluster near their hub. Same-centroid peers are spread on a short
// arc, sorted by peer id, for a deterministic layout.
func renderMultiHub(width, height int, state model.State) string {
	// Narrow multi-hub fallback: below 80 cols, render an endpoint-grouped
	// vertical list rather than try to fit hubs on a tiny canvas.
	if width < 80 {
		return renderMultiHubNarrow(width, state)
	}
	if height < 10 {
		height = 10
	}
	grid := newGrid(width, height)

	cx, cy := width/2, height/2
	outerRadius := float64(cy) - 2
	if outerRadius < 4 {
		outerRadius = 4
	}
	radiusX := outerRadius * 1.6
	if radiusX > float64(cx)-8 {
		radiusX = float64(cx) - 8
	}
	radiusY := outerRadius * 1.0
	if radiusY < 3 {
		radiusY = 3
	}

	endpoints := append([]model.Endpoint(nil), state.Endpoints...)
	sort.SliceStable(endpoints, func(i, j int) bool {
		return endpoints[i].ID < endpoints[j].ID
	})
	N := len(endpoints)

	type hubPos struct {
		ep model.Endpoint
		x  int
		y  int
	}
	hubs := make([]hubPos, N)
	hubByID := make(map[model.EndpointID]hubPos, N)
	for i, ep := range endpoints {
		angle := 2*math.Pi*float64(i)/float64(N) - math.Pi/2
		x := cx + int(math.Round(math.Cos(angle)*radiusX))
		y := cy + int(math.Round(math.Sin(angle)*radiusY))
		x = clamp(x, 0, width-1)
		y = clamp(y, 0, height-1)
		hubs[i] = hubPos{ep: ep, x: x, y: y}
		hubByID[ep.ID] = hubs[i]
	}

	// Union of peers across all endpoints; for each peer collect the set of
	// endpoints that see it.
	peerOwners := map[string][]model.EndpointID{}
	for _, ep := range endpoints {
		for pid := range state.Peers[ep.ID] {
			peerOwners[pid] = append(peerOwners[pid], ep.ID)
		}
	}

	// Group peers by their owner-set so same-centroid peers share an arc.
	groups := map[string][]string{} // key -> sorted peer ids
	keyOwners := map[string][]model.EndpointID{}
	for pid, eps := range peerOwners {
		sort.Slice(eps, func(i, j int) bool { return eps[i] < eps[j] })
		key := joinIDs(eps)
		groups[key] = append(groups[key], pid)
		keyOwners[key] = eps
	}
	for k := range groups {
		sort.Strings(groups[k])
	}

	// Sort keys deterministically so the renderer is reproducible.
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Place peer positions: centroid of the group's hubs, with same-centroid
	// peers fanned on a small arc.
	type peerPos struct {
		pid string
		x   int
		y   int
	}
	peerPositions := map[string]peerPos{}
	for _, k := range keys {
		eps := keyOwners[k]
		var sx, sy float64
		for _, eid := range eps {
			h := hubByID[eid]
			sx += float64(h.x)
			sy += float64(h.y)
		}
		cxc := sx / float64(len(eps))
		cyc := sy / float64(len(eps))
		// If a peer is exclusive to a single endpoint, its centroid IS the
		// hub position — which collides with the hub label. Nudge it toward
		// the canvas centre along the hub→centre vector so it sits between
		// the hub and the middle of the canvas (and only that hub draws an
		// edge to it).
		if len(eps) == 1 {
			dx := float64(cx) - cxc
			dy := float64(cy) - cyc
			d := math.Hypot(dx, dy)
			if d > 0 {
				step := math.Min(d*0.5, 8.0)
				cxc += dx / d * step
				cyc += dy / d * step
			}
		}
		members := groups[k]
		if len(members) == 1 {
			peerPositions[members[0]] = peerPos{members[0],
				clamp(int(math.Round(cxc)), 0, width-1),
				clamp(int(math.Round(cyc)), 0, height-1)}
			continue
		}
		// Fan on a circle of radius proportional to group size and how far
		// off the centroid is from the canvas centre.
		arc := math.Min(4.0, float64(len(members)))
		for i, pid := range members {
			angle := 2*math.Pi*float64(i)/float64(len(members)) - math.Pi/2
			x := int(math.Round(cxc + math.Cos(angle)*arc*1.5))
			y := int(math.Round(cyc + math.Sin(angle)*arc*0.7))
			peerPositions[pid] = peerPos{pid,
				clamp(x, 0, width-1),
				clamp(y, 0, height-1)}
		}
	}

	// Draw edges first so labels overwrite them.
	for pid, pp := range peerPositions {
		for _, eid := range peerOwners[pid] {
			h := hubByID[eid]
			drawEdge(grid, h.x, h.y, pp.x, pp.y)
		}
	}

	// Place peer markers / labels. Labels only at width>=100 (per spec).
	labelPeers := width >= 100
	// Iterate in sorted order for determinism.
	pids := make([]string, 0, len(peerPositions))
	for pid := range peerPositions {
		pids = append(pids, pid)
	}
	sort.Strings(pids)
	for _, pid := range pids {
		pp := peerPositions[pid]
		if labelPeers {
			lbl := shortPeer(pid)
			placeLabel(grid, pp.x-visibleLen(lbl)/2, pp.y, lbl)
		} else {
			placeLabel(grid, pp.x, pp.y, "•")
		}
	}

	// Hubs always labelled, drawn last so they win over edges.
	for _, h := range hubs {
		lbl := "◆ " + h.ep.Label
		placeLabel(grid, h.x-visibleLen(lbl)/2, h.y, lbl)
	}

	return gridToString(grid)
}

// renderMultiHubNarrow shows endpoints stacked, with each endpoint's peers
// listed below it. Used when the canvas is too narrow for the N-gon layout.
func renderMultiHubNarrow(width int, state model.State) string {
	var b strings.Builder
	endpoints := append([]model.Endpoint(nil), state.Endpoints...)
	sort.SliceStable(endpoints, func(i, j int) bool {
		return endpoints[i].ID < endpoints[j].ID
	})
	for _, ep := range endpoints {
		hdr := "◆ " + ep.Label + " (" + ep.Status.String() + ")"
		b.WriteString(truncate(hdr, width))
		b.WriteString("\n")
		peers := state.Peers[ep.ID]
		if len(peers) == 0 {
			b.WriteString(truncate("  (no peers)", width))
			b.WriteString("\n")
			continue
		}
		for _, pid := range sortedPeerIDs(peers) {
			b.WriteString(truncate("  ↔ "+shortPeer(pid), width))
			b.WriteString("\n")
		}
	}
	return b.String()
}

func joinIDs(eps []model.EndpointID) string {
	parts := make([]string, len(eps))
	for i, e := range eps {
		parts[i] = string(e)
	}
	return strings.Join(parts, "|")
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
