package ui

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/krisiasty/promtop/internal/expo"
	"github.com/krisiasty/promtop/internal/format"
	"github.com/krisiasty/promtop/internal/store"
)

type tableCols struct {
	prev, min, max, avg, p50, p95, p99, trend bool

	name, curW, prevW, statW int
}

// tableLayout applies the column priorities: ≥146 all columns, ≥100 drops
// PREV, P50, P95 and TREND, below 100 also MIN and MAX. NAME takes the rest.
func tableLayout(w int) tableCols {
	c := tableCols{prev: w >= 146, p50: w >= 146, p95: w >= 146, trend: w >= 146, min: w >= 100, max: w >= 100,
		avg: true, p99: true, curW: 11, prevW: 10, statW: 9}
	c.name = w - 3 - 4 - c.curW - 10 - 2*c.statW // mark, TYP, CURRENT, Δ, AVG, P99
	for _, col := range []struct {
		on bool
		w  int
	}{{c.prev, c.prevW}, {c.min, c.statW}, {c.max, c.statW}, {c.p50, c.statW}, {c.p95, c.statW}, {c.trend, 18}} {
		if col.on {
			c.name -= col.w
		}
	}
	return c
}

// dateNameMin is the NAME width kept when full dates widen the other columns.
const dateNameMin = 34

// dateLayout is tableLayout with every value column wide enough for a full
// date. Columns are added in priority order while NAME keeps dateNameMin.
func dateLayout(w int) tableCols {
	const cw = format.DateWidth + 1
	c := tableCols{curW: cw, prevW: cw, statW: cw}
	c.name = w - 3 - 4 - cw - 10 // mark, TYP, CURRENT, Δ
	for _, col := range []struct {
		on *bool
		w  int
	}{{&c.min, cw}, {&c.max, cw}, {&c.avg, cw}, {&c.p99, cw}, {&c.trend, 18}, {&c.prev, cw}, {&c.p95, cw}, {&c.p50, cw}} {
		if c.name-col.w < dateNameMin {
			break
		}
		*col.on = true
		c.name -= col.w
	}
	return c
}

func (m *Model) viewTable(lay layout, rows []*store.Series) body {
	th := &m.th
	c := tableLayout(lay.w)
	if m.showDates && slices.ContainsFunc(rows, isTime) {
		c = dateLayout(lay.w)
	}
	vis := lay.h - 1
	_, cur := m.selected(rows)
	off := clampOffset(cur, vis, len(rows))
	sk := m.effectiveSort()
	ind := func(on bool, s string) string {
		if on {
			return s
		}
		return ""
	}
	h := &row{}
	h.space(3).left("NAME"+ind(sk == SortName, " ▲"), c.name, th.dim).left("TYP", 4, th.dim).
		right("CURRENT"+ind(sk == SortCurrent, " ▼"), c.curW, th.dim)
	if c.prev {
		h.right("PREV", c.prevW, th.dim)
	}
	delta := "Δ"
	if sk == SortDeltaPct {
		delta = "Δ ▼"
	}
	h.right(delta, 10, th.dim)
	if c.min {
		h.right("MIN", c.statW, th.dim)
	}
	if c.max {
		h.right("MAX", c.statW, th.dim)
	}
	if c.avg {
		h.right("AVG", c.statW, th.dim)
	}
	if c.p50 {
		h.right("P50", c.statW, th.dim)
	}
	if c.p95 {
		h.right("P95", c.statW, th.dim)
	}
	if c.p99 {
		h.right("P99"+ind(sk == SortP99, " ▼"), c.statW, th.dim)
	}
	if c.trend {
		h.space(2).add("TREND", th.dim)
	}
	lines := []string{h.String(lay.w)}
	if len(rows) == 0 {
		lines = append(lines, "", "   "+th.dim.Render("No series match. Esc clears the filter, a shows all series."))
	}
	stale := m.st.Scrape.State() == store.Down
	now := m.now()
	for i := off; i < min(len(rows), off+vis); i++ {
		lines = append(lines, m.tableRow(rows[i], i == cur, stale, now, c, lay.w))
	}
	return body{lines: lines, status: m.tableStatus(rows, off, vis), statusStyle: th.fg,
		up: off, down: max(0, len(rows)-off-vis)}
}

func (m *Model) tableRow(s *store.Series, selected, stale bool, now time.Time, c tableCols, w int) string {
	th := &m.th
	x := m.stats(s)
	u := m.unit(s)
	r := &row{faint: stale}
	if selected {
		r.bg = th.c.sel
	}
	cursor, pin := " ", " "
	if selected {
		cursor = "▸"
	}
	if m.st.Pinned(s.Key) {
		pin = "●"
	}
	r.add(cursor+pin+" ", th.cyan)
	name, labels := splitName(s.Name, expo.LabelString(s.Labels), c.name-1)
	r.add(name, th.fg).add(labels, th.dim).space(c.name - format.Width(name) - format.Width(labels))
	tag, tst := th.typeTag(s.Type)
	r.left(tag, 4, tst).right(m.cell(x.Cur, u), c.curW, th.hiBold)
	if c.prev {
		r.right(m.cell(x.Prev, u), c.prevW, th.prev)
	}
	d, dst := m.signed(x.Delta, u), th.dim
	switch {
	case s.Type == expo.Counter && !s.ResetAt.IsZero() && now.Sub(s.ResetAt) < store.ResetHold:
		d, dst = "↺ reset", th.amber
	case x.Delta > 0:
		dst = th.green
	case x.Delta < 0:
		dst = th.red
	}
	r.right(d, 10, dst)
	statMax := m.cell(x.Max, u)
	if s.Hist != nil {
		statMax = m.statMax(s, x.Max, u)
	}
	for _, col := range []struct {
		on bool
		v  string
	}{{c.min, m.cell(x.Min, u)}, {c.max, statMax}, {c.avg, m.cell(x.Mean, u)}, {c.p50, m.cell(x.P50, u)},
		{c.p95, m.cell(x.P95, u)}, {c.p99, m.cell(x.P99, u)}} {
		if col.on {
			r.right(col.v, c.statW, th.stat)
		}
	}
	if c.trend {
		vals, _ := m.values(s)
		if s.Hist != nil && !s.Hist.IsGauge() {
			vals = m.histRates(s.Hist) // observations/s
		}
		r.space(2).add(format.Spark(tail(vals, 64), 16, math.NaN(), math.NaN()), th.cyan)
	}
	return r.String(w)
}

func (m *Model) tableStatus(rows []*store.Series, off, vis int) string {
	s := format.Int(len(rows)) + "/" + format.Int(len(m.st.Series())) + " series"
	if m.onlyPinned {
		s += " (pinned only)"
	}
	sortName := sortNames[m.sort]
	if m.st.HighCard() {
		sortName = "name (value sort off above 10k)"
	}
	s += " · " + strconv.Itoa(m.st.PinCount()) + " pinned · sort " + sortName
	if len(rows) > vis {
		s += " · rows " + strconv.Itoa(off+1) + "–" + strconv.Itoa(off+vis) + " of " + format.Int(len(rows))
	}
	return s
}

// splitName fits name+labels into w cells: the name wins, labels get the
// remainder, each truncated with "…".
func splitName(name, labels string, w int) (string, string) {
	if format.Width(name) >= w {
		return format.Truncate(name, w), ""
	}
	return name, format.Truncate(labels, w-format.Width(name))
}

func tail(v []float64, n int) []float64 {
	if len(v) > n {
		return v[len(v)-n:]
	}
	return v
}
