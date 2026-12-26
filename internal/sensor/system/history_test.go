package system

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/kyeotapp/kyeot/internal/sensor/text"
	"github.com/kyeotapp/kyeot/internal/sensor/text/texttest"
)

func withCPU(s Sample, at time.Time) Bundle {
	b := Build(s, at)
	b.addCPU([]cpuSample{{at.Unix() - 30, b.CPUPct}, {at.Unix(), b.CPUPct}}, at)
	return b
}

// show prints values readably; -1 is null.
func show(values []*float64) []float64 {
	out := make([]float64, len(values))
	for i, v := range values {
		out[i] = -1
		if v != nil {
			out[i] = *v
		}
	}
	return out
}

func ago(d time.Duration, pct *float64) cpuSample { return cpuSample{now.Add(-d).Unix(), pct} }

func TestCPUChart(t *testing.T) {
	var b Bundle
	b.Text = text.Map{}
	b.addCPU([]cpuSample{
		ago(24*time.Hour, f(99)),              // on the edge: outside the day
		ago(24*time.Hour-time.Second, f(50)),  // first slice of the day
		ago(20*time.Minute, f(70)),            // on the edge: outside 20 minutes
		ago(20*time.Minute-time.Second, f(8)), // first of 20 minutes
		ago(50*time.Second, f(10)),
		ago(30*time.Second, nil), // a failed measurement
		ago(0, f(21)),
		ago(-time.Minute, f(100)), // clock set back
	}, now)

	if got := show(b.CPU.Series[0].Values); !reflect.DeepEqual(got, []float64{8, -1, 10, -1, 21}) {
		t.Fatalf("20 minutes: %v", got)
	}
	if got := b.CPU.Labels; !reflect.DeepEqual(got, []string{"14:00:06", "", "14:19:15", "14:19:35", "14:20:05"}) {
		t.Fatalf("20 minute labels: %v", got)
	}
	var keys []string
	heads := map[string]float64{}
	for _, r := range b.CPU.Ranges {
		keys = append(keys, r.Key)
		heads[r.Key] = r.Head.Value
	}
	if !reflect.DeepEqual(keys, []string{"20m", "1h", "6h", "1d"}) {
		t.Fatalf("periods: %v", keys)
	}
	if b.CPU.Ranges[0].Labels != nil || b.CPU.Ranges[0].Series != nil {
		t.Fatal("the first period must use the outer labels and series")
	}
	if heads["20m"] != 13 {
		t.Fatalf("20 minute average: %v", heads)
	}
	hour := b.CPU.Ranges[1]
	got := show(hour.Series[0].Values)
	if len(got) != buckets || len(hour.Labels) != buckets || hour.Labels[buckets-1] != "14:20" {
		t.Fatalf("hour: %v %v", hour.Labels, got)
	}
	if got[59] != 15.5 || got[40] != 8 || got[39] != 70 || got[58] != -1 {
		t.Fatalf("hour slices: %v", got)
	}
	day := show(b.CPU.Ranges[3].Series[0].Values)
	if day[0] != 50 || day[1] != -1 {
		t.Fatalf("day slices: %v", day)
	}
}

func TestCPUChartIsEmptyWithoutNumbers(t *testing.T) {
	for name, samples := range map[string][]cpuSample{"no records": nil, "only failures": {ago(time.Minute, nil), ago(0, nil)}} {
		var b Bundle
		b.Text = text.Map{}
		b.addCPU(samples, now)
		raw, _ := json.Marshal(b.CPU)
		var got struct {
			Labels []string
			Series []struct{ Values []any }
		}
		json.Unmarshal(raw, &got)
		if got.Labels == nil || len(got.Labels) != 0 || len(got.Series[0].Values) != 0 {
			t.Errorf("%s: labels must be [] so the app hides the chart: %s", name, raw[:80])
		}
	}
}

func TestCPURecordsCrossMidnightAndExpire(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 11, 21, 23, 59, 45, 0, time.Local)
	old, other := filepath.Join(dir, "2026-11-20.tsv"), filepath.Join(dir, "0-notes.tsv")
	for _, p := range []string{old, other} {
		os.WriteFile(p, []byte("broken line\n1\tcpu=x\n"), 0o600)
	}
	if err := appendCPU(dir, f(30.5), at); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("yesterday's file is still read and must stay")
	}
	next := at.Add(30 * time.Second)
	if err := appendCPU(dir, nil, next); err != nil {
		t.Fatal(err)
	}
	got := readCPU(dir, next)
	if len(got) != 2 || got[0].at != at.Unix() || *got[0].pct != 30.5 || got[1].at != next.Unix() || got[1].pct != nil {
		t.Fatalf("%+v", got)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("a file from two days ago must be removed")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("a file that is not a day record must stay")
	}
}

func TestCPURecordSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	var last Bundle
	for i := range 2 {
		s := New(dir, func(raw json.RawMessage) { last = Bundle{}; json.Unmarshal(raw, &last) })
		s.Measure = func(context.Context) Sample { return Sample{CPU: f(float64(10 + i))} }
		s.Now = func() time.Time { return now.Add(time.Duration(i) * 30 * time.Second) }
		s.Publish(context.Background())
	}
	if got := show(last.CPU.Series[0].Values); !reflect.DeepEqual(got, []float64{10, 11}) {
		t.Fatalf("%v", got)
	}
}

func TestUnwritableRecordStillPublishes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o600)
	var got Bundle
	s := New(file, func(raw json.RawMessage) { json.Unmarshal(raw, &got) })
	s.Measure = func(context.Context) Sample { return full() }
	s.Publish(context.Background())
	if got.CPUPct == nil || *got.CPUPct != 23.4 {
		t.Fatalf("the tiles must not depend on the record: %+v", got)
	}
	if v := show(got.CPU.Series[0].Values); !reflect.DeepEqual(v, []float64{23.4}) {
		t.Fatalf("the chart must keep the new sample: %v", v)
	}
}

func TestCPUTextKeysMatchKorean(t *testing.T) {
	for _, s := range []Sample{full(), {CPUErr: ErrUnsupported}} {
		raw, _ := json.Marshal(withCPU(s, now))
		texttest.Check(t, raw)
	}
}

func BenchmarkPublishFullDay(b *testing.B) {
	dir := b.TempDir()
	for at := now.Add(-38 * time.Hour); at.Before(now); at = at.Add(30 * time.Second) {
		appendCPU(dir, f(23.4), at)
	}
	size := 0
	s := New(dir, func(raw json.RawMessage) { size = len(raw) })
	s.Measure = func(context.Context) Sample { return full() }
	s.Now = func() time.Time { return now }
	for b.Loop() {
		s.Publish(context.Background())
	}
	b.ReportMetric(float64(size), "bundle-bytes")
}

func TestReadCPUAfterClockAndZoneChange(t *testing.T) {
	dir := t.TempDir()
	seoul, la := time.FixedZone("KST", 9*3600), time.FixedZone("PST", -8*3600)
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, seoul)
	for _, d := range []time.Duration{0, 30 * time.Second, -5 * time.Minute} {
		if err := appendCPU(dir, f(10), at.Add(d)); err != nil {
			t.Fatal(err)
		}
	}
	got := readCPU(dir, at.In(la))
	if len(got) != 3 || got[0].at != at.Unix()-300 || got[2].at != at.Unix()+30 {
		t.Fatalf("records of the later zone's day, in time order: %+v", got)
	}
}

func TestCutMeasurementIsNotRecorded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	dir, pushed := t.TempDir(), false
	s := New(dir, func(json.RawMessage) { pushed = true })
	s.Measure = func(context.Context) Sample { cancel(); return Sample{CPUErr: context.Canceled} }
	s.Publish(ctx)
	if got := readCPU(dir, time.Now()); len(got) != 0 || pushed {
		t.Fatalf("a shutdown must leave no failed sample: %+v %v", got, pushed)
	}
}
