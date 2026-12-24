package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSummaryCountFormatting(t *testing.T) {
	for _, tc := range []struct{ name, unit string }{
		{"latency_seconds", ""}, {"payload_bytes", ""},
		{"latency", "seconds"}, {"payload", "bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, 0)
			for _, count := range []int{100, 110} {
				text := fmt.Sprintf("# TYPE %s summary\n", tc.name)
				if tc.unit != "" {
					text += fmt.Sprintf("# UNIT %s %s\n", tc.name, tc.unit)
				}
				text += fmt.Sprintf("%s{quantile=\"0.5\"} 0.01\n%s_sum 1\n%s_count %d\n", tc.name, tc.name, tc.name, count)
				f.apply(text)
			}
			// A count's rate is observations/s in either unit: never B/s.
			rate := f.model(146, 36)
			rate.showRate = true
			if got := countRow(t, rate, tc.name+"_count"); len(got) < 1 || got[0] != "10.0" {
				t.Errorf("count rate = %v, want 10.0 observations/s", got)
			}
			m := f.model(146, 36)
			m.showRate = false
			m.cursor = rowIndex(m, tc.name+"_count")
			if m.cursor < 0 {
				t.Fatal("summary count row is missing")
			}
			if got := countRow(t, m, tc.name+"_count"); len(got) < 2 || got[0] != "110" || got[1] != "100" {
				t.Errorf("raw count row = %v, want current 110 and previous 100", got)
			}
			press(m, "enter")
			popup := plain(m.render())
			if !strings.Contains(popup, "unit: —") {
				t.Error("count details should be dimensionless")
			}
			// Match label/value pairs so other popup text using these words cannot interfere.
			for label, want := range map[string]string{"current": "110", "previous": "100", "mean": "105", "min": "100", "max": "110"} {
				if !regexp.MustCompile(`(^|\s)` + label + `\s+` + want + `(\s|$)`).MatchString(popup) {
					t.Errorf("count %s should be %s:\n%s", label, want, popup)
				}
			}
		})
	}
}

// countRow returns the Table cells after the type tag of the row named name.
func countRow(t *testing.T, m *Model, name string) []string {
	t.Helper()
	for _, line := range plainLines(m.render()) {
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "▸"))
		if len(fields) > 1 && fields[0] == name && fields[1] == "ctr" {
			return fields[2:]
		}
	}
	t.Errorf("table row %s is missing", name)
	return nil
}

const lastBackup = "kbk_last_backup_timestamp_seconds"

// backupFixture has one timestamp four months ahead, in the next year, and the
// date its current value shows as.
func backupFixture(t *testing.T) (*fixture, string) {
	f := newFixture(t, 0)
	at := time.Date(2027, 1, 27, 21, 16, 59, 0, time.UTC)
	for i := range 3 {
		f.apply(fmt.Sprintf("%s{project=\"p1\",instance=\"i1\"} %d\nup 1\n", lastBackup, at.Unix()-int64(120*i)))
	}
	return f, "2027-01-27 21:12"
}

// Full dates must never be cut: every width shows them whole, with room left
// for the metric name, by dropping lower-priority columns.
func TestTimestampDatesFitTable(t *testing.T) {
	f, date := backupFixture(t)
	for _, w := range []int{80, 100, 101, 122, 145, 146, 147, 200, 286} {
		m := f.model(w, 36)
		press(m, "t")
		out := m.render()
		assertFrame(t, out, w, 36)
		line := plainLines(out)[4]
		if !strings.Contains(line, lastBackup) || !strings.Contains(line, " "+date) {
			t.Errorf("w=%d: row = %q, want the whole name and date", w, line)
		}
		if strings.Contains(strings.ReplaceAll(line, lastBackup, ""), "2027-01-27 …") || strings.Contains(line, "2027-…") {
			t.Errorf("w=%d: cut date in %q", w, line)
		}
	}
	m := f.model(286, 36)
	press(m, "t")
	if h := plainLines(m.render())[3]; !strings.Contains(h, "PREV") || !strings.Contains(h, "P95") || !strings.Contains(h, "TREND") {
		t.Errorf("a wide terminal keeps every column: %q", h)
	}
}

// Without a timestamp in the list, date mode changes nothing.
func TestDateModeKeepsLayoutWithoutTimestamps(t *testing.T) {
	f := newFixture(t, 0)
	f.apply("up 1\nlast_run_timestamp_seconds 0\n") // 0 means never: not a date
	m := f.model(146, 36)
	want := plainLines(m.render())[3:6]
	press(m, "t")
	if got := plainLines(m.render())[3:6]; !slices.Equal(got, want) {
		t.Errorf("layout changed:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTimestampDatesFitOtherViews(t *testing.T) {
	f, date := backupFixture(t)
	for _, w := range []int{80, 100, 102, 123, 140, 146, 200, 286} {
		for name, keys := range map[string][]string{"popup": {"enter"}, "history": {"2"}, "graph": {"3"}, "series": {"5", "t"}} {
			m := f.model(w, 40)
			if name == "series" && w < 146 {
				keys = append(keys, "enter")
			}
			press(m, keys...)
			out := m.render()
			assertFrame(t, out, w, 40)
			got := plain(out)
			if !strings.Contains(got, date) {
				t.Errorf("%s w=%d: no %q in\n%s", name, w, date, got)
			}
			if regexp.MustCompile(`20\d\d-[-\d: ]*…`).MatchString(got) {
				t.Errorf("%s w=%d: cut date in\n%s", name, w, got)
			}
		}
	}
	m := f.model(146, 40)
	press(m, "enter")
	if got := plain(m.render()); !regexp.MustCompile(`stddev\s+1m38s`).MatchString(got) {
		t.Errorf("stddev should be a duration:\n%s", got)
	}
	m = f.model(286, 40)
	press(m, "5")
	if got := plain(m.render()); !strings.Contains(got, "+123d8h") || !strings.Contains(got, `{project="p1",instance="i1"}`) {
		t.Errorf("Series should follow the switch and start on ages:\n%s", got)
	}
}

func TestTimestampHint(t *testing.T) {
	f, _ := backupFixture(t)
	m := f.model(200, 36)
	last := func() string { l := plainLines(m.render()); return l[len(l)-1] }
	if got := last(); !strings.Contains(got, "t dates") {
		t.Errorf("hints = %q, want t dates", got)
	}
	press(m, "t")
	if got := last(); !strings.Contains(got, "t ages") {
		t.Errorf("hints = %q, want t ages", got)
	}
	m = f.model(146, 36) // t replaces r on a timestamp row, so nothing else is pushed out
	if got := last(); !strings.Contains(got, "t dates") || !strings.Contains(got, "enter details") {
		t.Errorf("hints @146 = %q, want t and enter", got)
	}
	press(m, "5")
	if got := last(); !strings.Contains(got, "t dates") {
		t.Errorf("Series hints = %q, want t dates", got)
	}
	g := newFixture(t, 0)
	g.apply("up 1\n")
	m = g.model(200, 36)
	if got := last(); strings.Contains(got, "t dates") {
		t.Errorf("hints = %q, want no t without timestamps", got)
	}
}

func TestTimestampFormatting(t *testing.T) {
	f := newFixture(t, 0)
	lastRun := fixtureBase.Unix() - 3600
	boot := fixtureBase.Unix() - 5*24*3600
	payload := func(run int64) string {
		return fmt.Sprintf("job_last_success_timestamp_seconds %d\nnode_boot_time_seconds %d\n", run, boot)
	}
	f.apply(payload(lastRun))
	f.apply(payload(lastRun + 3))
	m := f.model(146, 36)
	m.cursor = 0
	lines := plainLines(m.render())
	job, bootRow := lines[4], lines[5]
	if !strings.Contains(job, " −59m58s ") || !strings.Contains(job, " −1h ") || !strings.Contains(job, " +3s ") {
		t.Errorf("timestamp row = %q, want ages", job)
	}
	if !strings.Contains(bootRow, " −5d ") {
		t.Errorf("older timestamp row = %q, want ages", bootRow)
	}
	press(m, "t")
	lines = plainLines(m.render())
	job, bootRow = lines[4], lines[5]
	if !strings.Contains(job, " 11:22:02 ") || !strings.Contains(job, " +3s ") {
		t.Errorf("same-day timestamp row = %q, want times", job)
	}
	if !strings.Contains(bootRow, " 2026-09-21 12:21 ") {
		t.Errorf("older timestamp row = %q, want full dates", bootRow)
	}
	press(m, "t")
	if got := plainLines(m.render())[5]; !strings.Contains(got, " −5d ") {
		t.Errorf("t should switch back to ages: %q", got)
	}
	for _, w := range []int{80, 146, 294} {
		mm := f.model(w, 36)
		assertFrame(t, mm.render(), w, 36)
	}

	press(m, "enter")
	popup := plain(m.render())
	if !strings.Contains(popup, "unit: timestamp") || !strings.Contains(popup, "2026-09-26 11:22:02 · 59m58s ago") {
		t.Errorf("details popup lacks full time:\n%s", popup)
	}
	press(m, "esc", "2")
	if hist := plainLines(m.render()); !strings.Contains(hist[3], "2026-09-26 11:22:02 · 59m58s ago") || !strings.Contains(hist[6], "11:22:02") {
		t.Errorf("history title/rows:\n%s\n%s", hist[3], hist[6])
	}
	press(m, "3")
	if g := plainLines(m.render()); !strings.Contains(g[3], "2026-09-26 11:22:02 · 59m58s ago") {
		t.Errorf("graph title = %q", g[3])
	}
}
