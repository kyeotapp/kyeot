package netwatch

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/sensor/text"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func TestJudge(t *testing.T) {
	ok := Raw{GW: "192.0.2.1", GwMs: "3.1", WanMs: "20.5", DNS: "NXDOMAIN"}
	cases := []struct {
		name string
		edit func(*Raw)
		want string
	}{
		{"normal", func(*Raw) {}, "OK"},
		{"no route", func(r *Raw) { r.GW, r.GwMs = "", "" }, "NO_ROUTE"},
		{"router unresponsive", func(r *Raw) { r.GwMs = "" }, "GW_DOWN"},
		{"WAN down", func(r *Raw) { r.WanMs, r.DNS = "", "" }, "WAN_DOWN"},
		{"DNS only fails", func(r *Raw) { r.DNS = "" }, "DNS_DOWN"},
		{"ping-only blocked is normal", func(r *Raw) { r.WanMs = "" }, "OK"},
	}
	for _, c := range cases {
		r := ok
		c.edit(&r)
		if got := Judge(r); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestBuildFromRealDay(t *testing.T) {
	recs := readRecords("testdata/2026-11-16.tsv")
	b := build(recs, "")
	if b.SamplesToday != 1031 {
		t.Fatalf("samples_today %d", b.SamplesToday)
	}
	if got := b.Status[2].Note; got != "1건" {
		t.Fatalf("today's outages %q, want 1건", got)
	}
	if len(b.Incidents) != 2 {
		t.Fatalf("incidents %+v", b.Incidents)
	}
	blip, outage := b.Incidents[0], b.Incidents[1]
	if blip.Title != "순간 끊김" || blip.Tone != "info" || !strings.HasPrefix(blip.Subtitle, "22:23~22:23, 43초") {
		t.Errorf("blip %+v", blip)
	}
	if outage.Title != "외부 연결 끊김" || outage.Tone != "danger" ||
		outage.Subtitle != "20:37~22:20, 1시간 42분, 외부 연결 끊김 238, 경로 없음 12, 공유기 응답 없음 2" {
		t.Errorf("outage %+v", outage)
	}
	if len(b.Flow.Labels) != flowN || b.Now.State != "정상" || b.Now.TCP == nil || *b.Now.TCP != 109 || b.Now.WanMs != nil {
		t.Errorf("now %+v flow %d", b.Now, len(b.Flow.Labels))
	}
}

func line(ts, st string, extra ...string) record {
	r := record{"ts": "2026-11-16 " + ts, "st": st, "asleep": "0", "pwr": "AC"}
	for _, e := range extra {
		k, v, _ := strings.Cut(e, "=")
		r[k] = v
	}
	return r
}

func TestSleepIsBoundary(t *testing.T) {
	recs := []record{
		line("10:00:00", "OK"),
		line("10:00:20", "WAN_DOWN"),
		line("10:05:00", "WAN_DOWN"), // during a 5-minute outage
		line("11:00:00", "NO_ROUTE", "asleep=1", "pwr=Battery"),
		line("11:00:20", "NO_ROUTE", "pwr=Battery"), // just woke, before Wi-Fi reconnects
		line("11:00:40", "OK"),
	}
	runs := outageRuns(recs)
	if len(runs) != 1 || runs[0].start != "2026-11-16 10:00:20" || runs[0].end != "2026-11-16 10:05:00" || runs[0].recovered != "" {
		t.Fatalf("sleep must split the run: %+v", runs)
	}
	// NO_ROUTE while plugged in is an outage even right after waking
	recs[4]["pwr"] = "AC"
	if runs := outageRuns(recs); len(runs) != 2 {
		t.Fatalf("AC NO_ROUTE is an outage: %d", len(runs))
	}
	// old records (no asleep field) are judged by gap
	old := record{"ts": "x", "gap": "121"}
	if !asleep(old) {
		t.Fatal("gap 121 means asleep")
	}
}

func TestOngoingAndDNSTone(t *testing.T) {
	recs := []record{line("09:00:00", "DNS_DOWN"), line("09:02:00", "DNS_DOWN")}
	b := build(recs, "")
	it := b.Incidents[0]
	if it.Tone != "warn" || it.Title != "DNS 실패" || !strings.HasSuffix(it.Subtitle, ", 진행 중") {
		t.Fatalf("%+v", it)
	}
	if b.Status[0].State != "warn" {
		t.Fatalf("now field %+v", b.Status[0])
	}
}

type fakeProbe struct {
	raw   Raw
	err   error
	snaps int
}

func (f *fakeProbe) Measure(context.Context) (Raw, error) { return f.raw, f.err }
func (f *fakeProbe) Snapshot(context.Context, Raw) string { f.snaps++; return "### fake\n" }

var (
	okRaw   = Raw{GW: "192.0.2.1", GwMs: "3", WanMs: "20", DNS: "NOERROR", TCP: "10", UDP: "2", Pwr: "AC"}
	gwDown  = Raw{GW: "192.0.2.1", DNS: "", TCP: "10", UDP: "2", Pwr: "AC"}
	wanDown = Raw{GW: "192.0.2.1", GwMs: "3", TCP: "10", UDP: "2", Pwr: "AC"}
)

func snaps(t *testing.T, dir string) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "snap", "*.txt"))
	for i, f := range files {
		files[i] = filepath.Base(f)
	}
	return files
}

func TestSnapshotOnlyWhenTurningBad(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 11, 16, 20, 0, 0, 0, time.Local)
	p := &fakeProbe{raw: okRaw}
	s := &Sensor{Dir: dir, Probe: p, Now: func() time.Time { return clock }}
	step := func(r Raw, d time.Duration) bool {
		clock = clock.Add(d)
		p.raw = r
		return s.Tick(context.Background())
	}
	step(okRaw, 0)
	if !step(gwDown, 20*time.Second) {
		t.Fatal("OK→GW_DOWN is a change")
	}
	if step(gwDown, 20*time.Second) {
		t.Fatal("GW_DOWN→GW_DOWN is not a change")
	}
	step(wanDown, 20*time.Second) // changes to a different abnormal state
	step(okRaw, 20*time.Second)
	step(gwDown, 3*time.Minute) // right after waking is excluded
	if got := snaps(t, dir); len(got) != 2 || !strings.HasSuffix(got[0], "-GW_DOWN.txt") || !strings.HasSuffix(got[1], "-WAN_DOWN.txt") {
		t.Fatalf("snapshot %v", got)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "snap", snaps(t, dir)[0]))
	if !strings.Contains(string(data), "### 직전 기록") || !strings.Contains(string(data), "st=GW_DOWN") {
		t.Fatalf("snapshot body\n%s", data)
	}
	day, _ := os.ReadFile(filepath.Join(dir, "2026-11-16.tsv"))
	lines := strings.Split(strings.TrimSpace(string(day)), "\n")
	if len(lines) != 6 || !strings.HasSuffix(lines[0], "\tgap=0\tasleep=0") || !strings.HasSuffix(lines[5], "\tgap=180\tasleep=1") {
		t.Fatalf("records\n%s", day)
	}
	if !strings.Contains(lines[1], "\tgw_ms=-\twan_ms=-\tdns=-\t") {
		t.Fatalf("empty values are - : %s", lines[1])
	}
}

func TestMeasureFailureIsShown(t *testing.T) {
	var pushed []byte
	p := &fakeProbe{err: errors.New("ping not found")}
	s := &Sensor{Dir: t.TempDir(), Probe: p, Push: func(b json.RawMessage) { pushed = b }}
	s.Tick(context.Background())
	s.Publish()
	var b Bundle
	if err := json.Unmarshal(pushed, &b); err != nil {
		t.Fatal(err)
	}
	if b.Status[0].Note != "측정 못 함: ping not found" || b.Now.State != "측정 못 함" {
		t.Fatalf("%+v %+v", b.Status[0], b.Now)
	}
	if files, _ := filepath.Glob(filepath.Join(s.Dir, "*.tsv")); len(files) != 0 {
		t.Fatal("do not record when measurement failed")
	}
	p.err, p.raw = nil, okRaw
	if !s.Tick(context.Background()) {
		t.Fatal("upload immediately when measurement recovers")
	}
	if b := s.Build(); b.Status[0].State != "ok" {
		t.Fatalf("after recovery %+v", b.Status[0])
	}
}

func TestCleanupKeeps30Days(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "snap"), 0o700)
	now := time.Now()
	old, fresh := filepath.Join(dir, "old.tsv"), filepath.Join(dir, "fresh.tsv")
	oldSnap := filepath.Join(dir, "snap", "old.txt")
	for _, f := range []string{old, fresh, oldSnap} {
		os.WriteFile(f, nil, 0o600)
	}
	past := now.Add(-31 * 24 * time.Hour)
	os.Chtimes(old, past, past)
	os.Chtimes(oldSnap, past, past)
	(&Sensor{Dir: dir}).cleanup()
	for f, want := range map[string]bool{old: false, oldSnap: false, fresh: true} {
		if _, err := os.Stat(f); (err == nil) != want {
			t.Errorf("%s exists=%v, want %v", f, err == nil, want)
		}
	}
}

func TestRunPublishesAndRefreshes(t *testing.T) {
	got := make(chan Bundle, 8)
	p := &fakeProbe{raw: okRaw}
	s := &Sensor{Dir: t.TempDir(), Probe: p, Every: time.Hour, PublishEvery: time.Hour, Push: func(raw json.RawMessage) {
		var b Bundle
		json.Unmarshal(raw, &b)
		got <- b
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	first := <-got
	if first.SamplesToday != 1 {
		t.Fatalf("once right at start: %+v", first)
	}
	s.Refresh()
	select {
	case b := <-got:
		if b.SamplesToday != 2 {
			t.Fatalf("refresh measures again: %d", b.SamplesToday)
		}
	case <-time.After(testlimit.Wait):
		t.Fatal("refresh was not uploaded")
	}
}

// Must equal the original netwatch_deck.py's build() output (+ samples_today), with now at 2026-11-17 00:05:00 and the same day as history.
func TestSameAsPythonOriginal(t *testing.T) {
	raw, _ := json.Marshal(realDay())
	want, err := os.ReadFile("testdata/2026-11-16.want.json")
	if err != nil {
		t.Fatal(err)
	}
	var a map[string]any
	var b any
	json.Unmarshal(raw, &a)
	json.Unmarshal(want, &b)
	delete(a, text.Field) // the Python original (agent example) sends only text, without a key table
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("Go\n%s\nPython\n%s", raw, want)
	}
}

// realDayNow is the clock the Python expectation was made with: just past midnight, so the hour period is half empty.
var realDayNow = time.Date(2026, 11, 17, 0, 5, 0, 0, time.Local)

func realDay() Bundle {
	recs := readRecords("testdata/2026-11-16.tsv")
	b := build(recs, "")
	b.addRanges(recs, realDayNow)
	return b
}

func TestFlowRangesPointsAndSpan(t *testing.T) {
	b := realDay()
	rs := b.Flow.Ranges
	if len(rs) != 4 || rs[0].Key != "20m" || rs[0].Labels != nil || rs[0].Series != nil {
		t.Fatalf("ranges %+v", rs)
	}
	cases := []struct {
		key, label, first string
		step              time.Duration
	}{{"1h", "1시간", "23:06", time.Minute}, {"6h", "6시간", "18:11", 6 * time.Minute}, {"1d", "하루", "00:29", 24 * time.Minute}}
	for i, c := range cases {
		r := rs[i+1]
		if r.Key != c.key || r.Label != c.label || len(r.Labels) != flowBuckets || len(r.Series) != 2 {
			t.Fatalf("%s: %+v", c.key, r)
		}
		for _, s := range r.Series {
			if len(s.Values) != flowBuckets {
				t.Fatalf("%s %s: %d points", c.key, s.Name, len(s.Values))
			}
		}
		if r.Labels[0] != c.first || r.Labels[flowBuckets-1] != "00:05" {
			t.Errorf("%s spans %s..%s, want %s..00:05", c.key, r.Labels[0], r.Labels[flowBuckets-1], c.first)
		}
		if got := realDayNow.Add(-c.step * (flowBuckets - 1)).Format("15:04"); got != c.first {
			t.Errorf("%s: first slice %s is not %d steps of %s before now", c.key, got, flowBuckets-1, c.step)
		}
	}
	if hour := rs[1].Series[0].Values; hour[flowBuckets-1] != nil || hour[0] == nil {
		t.Errorf("hour: the slices after the last sample (23:59:57) are empty, the first is not: %v %v", hour[0], hour[flowBuckets-1])
	}
}

func TestFlowRangeAverages(t *testing.T) {
	now := time.Date(2026, 11, 16, 10, 0, 0, 0, time.Local)
	recs := []record{
		line("08:59:59", "OK", "gw_ms=100", "wan_ms=100"), // before the hour
		line("09:00:00", "OK", "gw_ms=100", "wan_ms=100"), // the window is open at its start
		line("09:00:20", "OK", "gw_ms=1", "wan_ms=10"),
		line("09:00:40", "WAN_DOWN", "gw_ms=2", "wan_ms=-"), // the internet failed inside slice 0
		line("09:01:00", "OK", "gw_ms=4", "wan_ms=12"),      // a slice's end belongs to it
		line("09:01:01", "OK", "gw_ms=5", "wan_ms=13"),      // one second later is the next slice
		line("09:10:00", "OK", "gw_ms=50", "wan_ms=50", "asleep=1"),
		line("09:10:10", "NO_ROUTE", "gw_ms=-", "wan_ms=-", "pwr=Battery"), // waking on battery, still dozing
		line("09:10:30", "OK", "gw_ms=3", "wan_ms=11"),
		line("10:00:00", "OK", "gw_ms=7.006", "wan_ms=20"),
		line("10:00:01", "OK", "gw_ms=100", "wan_ms=100"), // after now
	}
	labels, gw, wan := bucketed(recs, now, time.Hour)
	if labels[0] != "09:01" || labels[1] != "09:02" || labels[flowBuckets-1] != "10:00" {
		t.Fatalf("labels %s %s..%s", labels[0], labels[1], labels[flowBuckets-1])
	}
	val := func(p *float64) any {
		if p == nil {
			return nil
		}
		return *p
	}
	got := []any{val(gw[0]), val(wan[0]), val(gw[1]), val(wan[1]), val(gw[2]), val(gw[10]), val(wan[10]), val(wan[30]), val(gw[59]), val(wan[59])}
	want := []any{2.33, nil, 5.0, 13.0, nil, 3.0, 11.0, nil, 7.01, 20.0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v\n(slice 0: router averages, internet empty for its failure; slice 10: dozing samples left out)", got, want)
	}
}

// The two-file path (yesterday + today) matches the Python original. The 2026-11-15 file is part of the 16th moved a day back.
func TestRangesSameAsPythonAcrossTwoFiles(t *testing.T) {
	now := time.Date(2026, 11, 16, 15, 0, 0, 0, time.Local)
	b := (&Sensor{Dir: "testdata", Now: func() time.Time { return now }}).Build()
	raw, _ := json.Marshal(b.Flow.Ranges)
	want, err := os.ReadFile("testdata/2026-11-16.ranges.want.json")
	if err != nil {
		t.Fatal(err)
	}
	var got, exp any
	json.Unmarshal(raw, &got)
	json.Unmarshal(want, &exp)
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("Go\n%s\nPython\n%s", raw, want)
	}
	if b.Flow.Ranges[3].Head == nil || b.Flow.Ranges[3].Head.Value == realDay().Flow.Ranges[3].Head.Value {
		t.Fatal("the day period should read yesterday's file too")
	}
}

func TestBuildWithoutYesterday(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 17, 0, 30, 0, 0, time.Local)
	os.WriteFile(filepath.Join(dir, "2026-11-17.tsv"), []byte("2026-11-17 00:29:40\tst=OK\tgw_ms=2\twan_ms=8\n"), 0o600)
	b := (&Sensor{Dir: dir, Now: func() time.Time { return now }}).Build()
	if len(b.Flow.Ranges) != 4 || b.Flow.Ranges[3].Head == nil || b.Flow.Ranges[3].Head.Value != 8 {
		t.Fatalf("no yesterday file draws from today alone: %+v", b.Flow.Ranges)
	}
}

func TestBuildReadsYesterdayForTheDay(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 17, 0, 30, 0, 0, time.Local)
	os.WriteFile(filepath.Join(dir, "2026-11-16.tsv"), []byte("2026-11-16 12:00:00\tst=OK\tgw_ms=3\twan_ms=9\n2026-11-16 23:59:50\tst=GW_DOWN\tgw_ms=-\twan_ms=-\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "2026-11-17.tsv"), []byte("2026-11-17 00:29:40\tst=OK\tgw_ms=2\twan_ms=8\n"), 0o600)
	b := (&Sensor{Dir: dir, Now: func() time.Time { return now }}).Build()
	if b.SamplesToday != 1 || len(b.Incidents) != 0 || len(b.Flow.Labels) != 1 {
		t.Fatalf("status and incidents stay on today: samples %d incidents %+v flow %d", b.SamplesToday, b.Incidents, len(b.Flow.Labels))
	}
	day := b.Flow.Ranges[3].Series[0].Values
	n := 0
	for _, v := range day {
		if v != nil {
			n++
		}
	}
	if n != 2 || day[flowBuckets-1] == nil || *day[flowBuckets-1] != 2 {
		t.Fatalf("day period should hold yesterday noon and today: %d points, last %v", n, day[flowBuckets-1])
	}
	heads := map[string]any{}
	for _, r := range b.Flow.Ranges {
		if r.Head == nil {
			heads[r.Key] = nil
			continue
		}
		if r.Head.Label != "외부 평균" {
			t.Fatalf("%s head %+v", r.Key, r.Head)
		}
		heads[r.Key] = r.Head.Value
	}
	if want := map[string]any{"20m": 8.0, "1h": 8.0, "6h": 8.0, "1d": 8.5}; !reflect.DeepEqual(heads, want) {
		t.Fatalf("heads are the internet average of what each period draws: %v, want %v", heads, want)
	}
	if h := realDay().Flow.Ranges[0].Head; h == nil || h.Label != "공유기 평균" {
		t.Fatalf("a period with no internet number heads with the router average: %+v", h)
	}
	if h := headOf([]*float64{nil}, nil); h != nil {
		t.Fatalf("no number, no head: %+v", h)
	}
}
