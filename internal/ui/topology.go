package ui

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/edjroz/defra-control/internal/model"
)

const narrowThreshold = 60

// Topology palette. Pulled out as vars so a future --theme flag can override.
var (
	hubLocalStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true) // cyan, our own node
	hubOKStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("10")).Bold(true) // green
	hubSeedStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true) // yellow — the rig's anchor
	hubReplicatorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("13")).Bold(true) // magenta — replicator target
	hubStaleStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true) // yellow (status overrides role)
	hubBadStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true)  // red
	peerExclusiveStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("7"))             // light gray
	peerSharedStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true)  // blue — bridges hubs
	peerReplStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("13")).Bold(true) // magenta — replicator target
	edgeStyle          = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))             // dim gray
)

func visibleLen(s string) int { return utf8.RuneCountInString(s) }

// visualWidth returns the rendered cell width of a string, i.e. its rune
// count with ANSI escape sequences excluded. The layout code uses
// visibleLen because it works on uncolored labels; tests and any
// post-render width assertions should use this instead.
func visualWidth(s string) int { return utf8.RuneCountInString(stripANSI(s)) }

// stripANSI removes CSI escape sequences of the form "\x1b[...<letter>".
// Good enough for the simple foreground/background/style codes lipgloss
// emits; sufficient for width arithmetic in tests.
func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) {
				c := s[j]
				j++
				if (c >= 0x40 && c <= 0x7e) {
					break
				}
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// endpointByPeerID returns a map from a known endpoint's PeerID to its
// Endpoint value. Endpoints whose snapshot has not yet populated an
// Identity.PeerID (e.g. an unreachable remote) are skipped.
func endpointByPeerID(state model.State) map[string]model.Endpoint {
	out := make(map[string]model.Endpoint, len(state.Endpoints))
	for _, e := range state.Endpoints {
		if e.Identity.PeerID != "" {
			out[e.Identity.PeerID] = e
		}
	}
	return out
}

// peerDisplay is the canonical "what should we show for this peer id"
// helper. Known endpoints get their friendly label (e.g. "w1"); unknown
// peers fall back to the truncated PeerID. The boolean lets the layout
// elide known peers as hub-to-hub edges rather than placing them as
// separate nodes.
func peerDisplay(state model.State, peerID string) (string, bool) {
	if e, ok := endpointByPeerID(state)[peerID]; ok {
		return e.Label, true
	}
	return shortPeer(peerID), false
}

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
		label, _ := peerDisplay(state, id)
		b.WriteString(truncate("  ↔ "+label, width))
		b.WriteString("\n")
	}
	return b.String()
}

func renderStar(width, height int, state model.State) string {
	if height < 8 {
		height = 8
	}
	g := newRGrid(width, height)

	cx, cy := width/2, height/2
	selfLbl := "◆ " + shortPeer(state.LocalIdentity().PeerID)

	peers := sortedPeerIDs(state.Peers[model.LocalEndpoint])
	if len(peers) == 0 {
		empty := "(no peers connected)"
		g.place(cx-visibleLen(empty)/2, cy-1, empty, nil)
		g.place(cx-visibleLen(selfLbl)/2, cy+1, selfLbl, &hubLocalStyle)
		return g.String()
	}

	radiusX := float64(cx) - 12
	if radiusX < 6 {
		radiusX = 6
	}
	radiusY := float64(cy) - 2
	if radiusY < 3 {
		radiusY = 3
	}

	replTargets := replicatorTargets(state)

	for i, p := range peers {
		angle := 2*math.Pi*float64(i)/float64(len(peers)) - math.Pi/2
		x := cx + int(math.Round(math.Cos(angle)*radiusX))
		y := cy + int(math.Round(math.Sin(angle)*radiusY))
		x = clamp(x, 0, width-1)
		y = clamp(y, 0, height-1)
		g.drawEdge(cx, cy, x, y)
		lbl, _ := peerDisplay(state, p)
		if _, ok := replTargets[p]; ok {
			lbl = "★ " + lbl
			g.place(x-visibleLen(lbl)/2, y, lbl, &peerReplStyle)
		} else {
			g.place(x-visibleLen(lbl)/2, y, lbl, &peerExclusiveStyle)
		}
	}
	g.place(cx-visibleLen(selfLbl)/2, cy, selfLbl, &hubLocalStyle)
	return g.String()
}

// renderMultiHub draws N hubs (one per endpoint) on a regular N-gon and
// places each peer at the centroid of the endpoints that see it. Peers
// observed by multiple hubs gravitate to the canvas centre; single-endpoint
// peers cluster near their hub. Each (hub, peer-group) emits ONE edge to
// the group's centroid — not one per peer — so visually-coincident peers
// no longer produce stacked, offset parallel lines.
func renderMultiHub(width, height int, state model.State) string {
	if width < 80 {
		return renderMultiHubNarrow(width, state)
	}
	if height < 10 {
		height = 10
	}
	g := newRGrid(width, height)

	cx, cy := width/2, height/2

	// Tighter layout than v0.0.3 — clamp the X radius so hubs do not get
	// stranded in the corners of wide terminals with most of the canvas
	// empty between them.
	radiusX := math.Min(float64(cy)*2.2, float64(cx)*0.42)
	if radiusX < 8 {
		radiusX = 8
	}
	radiusY := math.Min(float64(cy)*0.85, float64(cy)-2)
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

	// Reverse map from a known endpoint's PeerID back to its Endpoint, so
	// peers we already render as hubs are not also placed as peer nodes.
	knownByPeerID := endpointByPeerID(state)

	// Canonical hub-to-hub edges: when endpoint A's active-peers list
	// contains endpoint B's PeerID, A and B are connected. The key is the
	// lex-sorted pair, so we never draw the same edge twice (A→B and B→A
	// is one line). Self-edges (an endpoint seeing its own PeerID, which
	// libp2p can briefly report) are dropped.
	hubEdges := map[[2]model.EndpointID]struct{}{}
	for _, ep := range endpoints {
		for pid := range state.Peers[ep.ID] {
			matched, ok := knownByPeerID[pid]
			if !ok || matched.ID == ep.ID {
				continue
			}
			a, b := ep.ID, matched.ID
			if a > b {
				a, b = b, a
			}
			hubEdges[[2]model.EndpointID{a, b}] = struct{}{}
		}
	}

	// Union of peers across all endpoints, EXCLUDING those that are
	// themselves known endpoints. Those flow through hubEdges instead.
	peerOwners := map[string][]model.EndpointID{}
	for _, ep := range endpoints {
		for pid := range state.Peers[ep.ID] {
			if _, known := knownByPeerID[pid]; known {
				continue
			}
			peerOwners[pid] = append(peerOwners[pid], ep.ID)
		}
	}

	// Group peers by their owner-set so same-centroid peers share an arc.
	groups := map[string][]string{}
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

	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Group centroids — one (x, y) per group, used both for laying out the
	// peers AND for the single edge that each owning hub draws.
	type centroid struct{ x, y float64 }
	groupCentroid := map[string]centroid{}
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
		groupCentroid[k] = centroid{cxc, cyc}
	}

	type peerPos struct{ x, y int }
	peerPositions := map[string]peerPos{}
	for _, k := range keys {
		c := groupCentroid[k]
		members := groups[k]
		if len(members) == 1 {
			peerPositions[members[0]] = peerPos{
				clamp(int(math.Round(c.x)), 0, width-1),
				clamp(int(math.Round(c.y)), 0, height-1),
			}
			continue
		}
		arc := math.Min(4.0, float64(len(members)))
		for i, pid := range members {
			angle := 2*math.Pi*float64(i)/float64(len(members)) - math.Pi/2
			x := int(math.Round(c.x + math.Cos(angle)*arc*1.5))
			y := int(math.Round(c.y + math.Sin(angle)*arc*0.7))
			peerPositions[pid] = peerPos{
				clamp(x, 0, width-1),
				clamp(y, 0, height-1),
			}
		}
	}

	// One edge per (hub, group), not per (hub, peer). The previous algorithm
	// drew N×M edges between an N-hub mesh and M peers in the same group;
	// rounding meant adjacent edges sat in slightly offset rows and produced
	// the stacked-horizontal-lines artifact. Collapsing to a single edge per
	// group eliminates that.
	for _, k := range keys {
		c := groupCentroid[k]
		tx := clamp(int(math.Round(c.x)), 0, width-1)
		ty := clamp(int(math.Round(c.y)), 0, height-1)
		for _, eid := range keyOwners[k] {
			h := hubByID[eid]
			g.drawEdge(h.x, h.y, tx, ty)
		}
	}

	// Hub-to-hub edges: one straight line per pair of endpoints that see
	// each other. Deterministic iteration so the layout is reproducible.
	hubPairs := make([][2]model.EndpointID, 0, len(hubEdges))
	for p := range hubEdges {
		hubPairs = append(hubPairs, p)
	}
	sort.Slice(hubPairs, func(i, j int) bool {
		if hubPairs[i][0] != hubPairs[j][0] {
			return hubPairs[i][0] < hubPairs[j][0]
		}
		return hubPairs[i][1] < hubPairs[j][1]
	})
	for _, pair := range hubPairs {
		a, ok1 := hubByID[pair[0]]
		b, ok2 := hubByID[pair[1]]
		if !ok1 || !ok2 {
			continue
		}
		g.drawEdge(a.x, a.y, b.x, b.y)
	}

	replTargets := replicatorTargets(state)
	labelPeers := width >= 100

	pids := make([]string, 0, len(peerPositions))
	for pid := range peerPositions {
		pids = append(pids, pid)
	}
	sort.Strings(pids)
	for _, pid := range pids {
		pp := peerPositions[pid]
		shared := len(peerOwners[pid]) > 1
		_, isRepl := replTargets[pid]

		var style *lipgloss.Style
		switch {
		case isRepl:
			style = &peerReplStyle
		case shared:
			style = &peerSharedStyle
		default:
			style = &peerExclusiveStyle
		}

		if labelPeers {
			lbl, _ := peerDisplay(state, pid)
			if isRepl {
				lbl = "★ " + lbl
			}
			g.place(pp.x-visibleLen(lbl)/2, pp.y, lbl, style)
		} else {
			marker := "•"
			if isRepl {
				marker = "★"
			}
			g.place(pp.x, pp.y, marker, style)
		}
	}

	// Hubs always labelled, drawn last so they win over edges.
	hubReplicatorTargetIDs := localReplicatorTargets(state)
	for _, h := range hubs {
		lbl := "◆ " + h.ep.Label
		style := hubStyleFor(h.ep, hubReplicatorTargetIDs)
		g.place(h.x-visibleLen(lbl)/2, h.y, lbl, style)
	}

	return g.String()
}

// hubStyleFor picks a hub color. Precedence (v0.0.7):
//  1. unhealthy status (stale / unreachable / unauthorized / p2p-disabled)
//     always wins — the rig's anchor turning red is more important
//     than its role.
//  2. local endpoint                       → cyan
//  3. endpoint named "seed"                → yellow (rig anchor)
//  4. endpoint is a replicator target on the LOCAL node's replicators
//     map — meaning local pushes data here                       → magenta
//  5. otherwise                            → green
//
// replicatorTargetIDs is the precomputed set passed by the caller so we
// do not re-walk state on every hub.
func hubStyleFor(e model.Endpoint, replicatorTargetIDs map[string]struct{}) *lipgloss.Style {
	switch e.Status {
	case model.EndpointStale:
		return &hubStaleStyle
	case model.EndpointUnreachable, model.EndpointUnauthorized, model.EndpointP2PDisabled:
		return &hubBadStyle
	}
	if e.Local || e.ID == model.LocalEndpoint {
		return &hubLocalStyle
	}
	if e.ID == "seed" {
		return &hubSeedStyle
	}
	if e.Identity.PeerID != "" {
		if _, ok := replicatorTargetIDs[e.Identity.PeerID]; ok {
			return &hubReplicatorStyle
		}
	}
	return &hubOKStyle
}

// replicatorTargets returns the set of peer ids that appear as the target
// of a replicator on any endpoint. Used for peer-node coloring (a peer
// dot becomes magenta when ANY endpoint replicates to it).
func replicatorTargets(s model.State) map[string]struct{} {
	out := map[string]struct{}{}
	for _, byEndpoint := range s.Replicators {
		for pid := range byEndpoint {
			out[pid] = struct{}{}
		}
	}
	return out
}

// localReplicatorTargets is the LOCAL-only equivalent: peer ids the
// local node's replicators push to. Used for hub coloring so the
// magenta highlight means "this hub is one of my outbound replication
// targets", matching the user's mental model of "my data flows here".
func localReplicatorTargets(s model.State) map[string]struct{} {
	out := map[string]struct{}{}
	for pid := range s.Replicators[model.LocalEndpoint] {
		out[pid] = struct{}{}
	}
	return out
}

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
			label, _ := peerDisplay(state, pid)
			b.WriteString(truncate("  ↔ "+label, width))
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

// rGrid (rendered grid) holds a rune canvas plus a list of color bands
// applied at serialization time. Layout code can place labels and draw
// edges using simple x/y operations; coloring is done in one pass by
// String, which splits each row into [unstyled prefix][styled band][...]
// so ANSI escapes never collide with column accounting.
type rGrid struct {
	cells [][]rune
	bands []colorBand
}

type colorBand struct {
	row, start, end int // end is exclusive
	style           lipgloss.Style
}

func newRGrid(w, h int) *rGrid {
	cells := make([][]rune, h)
	for i := range cells {
		cells[i] = make([]rune, w)
		for j := range cells[i] {
			cells[i][j] = ' '
		}
	}
	return &rGrid{cells: cells}
}

func (g *rGrid) place(x, y int, label string, style *lipgloss.Style) {
	if y < 0 || y >= len(g.cells) {
		return
	}
	row := g.cells[y]
	startCol := -1
	endCol := -1
	col := x
	for _, r := range label {
		if col >= 0 && col < len(row) {
			row[col] = r
			if startCol == -1 {
				startCol = col
			}
			endCol = col + 1
		}
		col++
	}
	if startCol < 0 {
		return
	}
	// Labels overwrite the underlying runes, so any prior band on the
	// same row that intersected this label's range no longer applies —
	// the cells beneath it are different characters now. Drop them.
	// Edges and labels both go through here; edges are short (one cell
	// each) so collateral damage is minimal.
	filtered := g.bands[:0]
	for _, b := range g.bands {
		if b.row == y && b.start < endCol && b.end > startCol {
			continue
		}
		filtered = append(filtered, b)
	}
	g.bands = filtered
	if style != nil {
		g.bands = append(g.bands, colorBand{row: y, start: startCol, end: endCol, style: *style})
	}
}

// drawEdge picks ONE rune from the edge's overall slope and writes it
// at every cell along the Bresenham-style path. A near-vertical line
// is a stack of │, a near-horizontal one is a run of ─; lines with a
// real diagonal angle pick ╱ or ╲. This is the fix for the user-visible
// 'broken line' artifact, where the previous per-step rune choice
// produced mixed ─/╱/│ stairs on near-axis slopes.
func (g *rGrid) drawEdge(x0, y0, x1, y1 int) {
	dx := x1 - x0
	dy := y1 - y0
	steps := int(math.Max(math.Abs(float64(dx)), math.Abs(float64(dy))))
	if steps < 2 {
		return
	}
	stepX := float64(dx) / float64(steps)
	stepY := float64(dy) / float64(steps)
	r := edgeRune(dx, dy)
	for i := 1; i < steps; i++ {
		x := x0 + int(math.Round(float64(i)*stepX))
		y := y0 + int(math.Round(float64(i)*stepY))
		if y < 0 || y >= len(g.cells) || x < 0 || x >= len(g.cells[0]) {
			continue
		}
		if g.cells[y][x] == ' ' {
			g.cells[y][x] = r
			g.bands = append(g.bands, colorBand{row: y, start: x, end: x + 1, style: edgeStyle})
		}
	}
}

// edgeRune buckets a (dx, dy) into one of four line characters.
// The 3:1 thresholds match the original stepRune's intent: a line
// whose dy is more than 3x its dx is "vertical enough" to render as │,
// and vice versa. Anything in between uses the diagonal that matches
// the slope sign.
func edgeRune(dx, dy int) rune {
	ax := absInt(dx)
	ay := absInt(dy)
	switch {
	case ay == 0:
		return '─'
	case ax == 0:
		return '│'
	case ay*3 < ax:
		return '─'
	case ax*3 < ay:
		return '│'
	case (dx > 0) == (dy > 0):
		return '╲'
	default:
		return '╱'
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// String serializes the grid with color bands applied. Within a row,
// bands are sorted by start column; overlapping bands are not supported
// (we render last-write-wins on the underlying runes, then apply each
// band's style independently — overlap would emit nested ANSI sequences,
// which terminals render unpredictably, so layout callers must avoid it).
func (g *rGrid) String() string {
	bandsByRow := map[int][]colorBand{}
	for _, b := range g.bands {
		bandsByRow[b.row] = append(bandsByRow[b.row], b)
	}
	var out strings.Builder
	for y, row := range g.cells {
		bands := bandsByRow[y]
		sort.SliceStable(bands, func(i, j int) bool { return bands[i].start < bands[j].start })
		// Trim trailing spaces in the row for compact rendering — but stop
		// trimming at the last band's end so we never strip inside a styled
		// region.
		trimEnd := len(row)
		for trimEnd > 0 && row[trimEnd-1] == ' ' {
			trimEnd--
		}
		for _, b := range bands {
			if b.end > trimEnd {
				trimEnd = b.end
			}
		}

		cursor := 0
		for _, b := range bands {
			if b.start < cursor {
				continue // overlap, last-write-wins is enforced upstream
			}
			if b.start > cursor {
				out.WriteString(string(row[cursor:b.start]))
			}
			out.WriteString(b.style.Render(string(row[b.start:b.end])))
			cursor = b.end
		}
		if cursor < trimEnd {
			out.WriteString(string(row[cursor:trimEnd]))
		}
		out.WriteString("\n")
	}
	return out.String()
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
