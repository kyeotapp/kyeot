package system

import (
	"bufio"
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/sensor/text"
)

const (
	recentSpan = 20 * time.Minute
	gapSeconds = 90 // samples further apart (asleep, server off) are not joined
	buckets    = 60 // points of each longer period
	dayLayout  = "2006-01-02"
)

// spans are the longer periods, the same ones the network chart has.
var spans = []struct {
	key, label string
	dur        time.Duration
}{{"1h", "1시간", time.Hour}, {"6h", "6시간", 6 * time.Hour}, {"1d", "하루", 24 * time.Hour}}

// cpuSample is one recorded measurement. A nil pct is a failed one.
type cpuSample struct {
	at  int64 // unix seconds
	pct *float64
}

type series struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
	Color  string     `json:"color"`
}

type rangeHead struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// flowRange is one period button. The first leaves labels and series out, so the chart uses the outer ones.
type flowRange struct {
	Key    string     `json:"key"`
	Label  string     `json:"label"`
	Labels []string   `json:"labels,omitempty"`
	Series []series   `json:"series,omitempty"`
	Head   *rangeHead `json:"head,omitempty"`
}

// flow has the same shape as netwatch.flow.
type flow struct {
	Labels []string    `json:"labels"`
	Series []series    `json:"series"`
	Ranges []flowRange `json:"ranges"`
}

func dayFile(dir string, t time.Time) string { return filepath.Join(dir, t.Format(dayLayout)+".tsv") }

// appendCPU adds one line to today's file. The first line of a day drops files older than yesterday, which no period reads.
func appendCPU(dir string, pct *float64, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := dayFile(dir, now)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		removeOldDays(dir, now)
	}
	value := "-"
	if pct != nil {
		value = num(*pct)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%d\tcpu=%s\n", now.Unix(), value)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func removeOldDays(dir string, now time.Time) {
	yesterday := now.AddDate(0, 0, -1).Format(dayLayout)
	files, _ := filepath.Glob(filepath.Join(dir, "*.tsv"))
	for _, path := range files {
		day := strings.TrimSuffix(filepath.Base(path), ".tsv")
		if _, err := time.Parse(dayLayout, day); err == nil && day < yesterday {
			os.Remove(path)
		}
	}
}

// readCPU reads the records around today, oldest first. Broken lines are skipped. Tomorrow's file exists after moving to an earlier time zone.
func readCPU(dir string, now time.Time) []cpuSample {
	var out []cpuSample
	for _, day := range []time.Time{now.AddDate(0, 0, -1), now, now.AddDate(0, 0, 1)} {
		f, err := os.Open(dayFile(dir, day))
		if err != nil {
			continue
		}
		for sc := bufio.NewScanner(f); sc.Scan(); {
			ts, value, ok := strings.Cut(sc.Text(), "\tcpu=")
			at, err := strconv.ParseInt(ts, 10, 64)
			if !ok || err != nil {
				continue
			}
			s := cpuSample{at: at}
			if pct, err := strconv.ParseFloat(value, 64); err == nil {
				s.pct = &pct
			} else if value != "-" {
				continue
			}
			out = append(out, s)
		}
		f.Close()
	}
	slices.SortStableFunc(out, func(a, b cpuSample) int { return cmp.Compare(a.at, b.at) }) // the clock may have been set back
	return out
}

func averageOf(values []*float64) *float64 {
	sum, n := 0.0, 0
	for _, v := range values {
		if v != nil {
			sum += *v
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return round1(sum / float64(n))
}

func headOf(values []*float64) *rangeHead {
	if avg := averageOf(values); avg != nil {
		return &rangeHead{"평균", *avg}
	}
	return nil
}

// bucketed averages the samples over equal slices of (now-dur, now]. A slice without a number (asleep, server off) is null, so the line breaks there.
func bucketed(samples []cpuSample, now time.Time, dur time.Duration) ([]string, []*float64) {
	span := int64(dur.Seconds())
	start := now.Unix() - span
	var parts [buckets][]*float64
	for _, s := range samples {
		if s.at > start && s.at <= now.Unix() {
			i := (s.at - start - 1) * buckets / span
			parts[i] = append(parts[i], s.pct)
		}
	}
	labels, values := make([]string, buckets), make([]*float64, buckets)
	for i := range parts {
		labels[i] = time.Unix(start+int64(i+1)*span/buckets, 0).In(now.Location()).Format("15:04")
		values[i] = averageOf(parts[i])
	}
	return labels, values
}

// addCPU fills the CPU chart: every sample of the last 20 minutes, and the longer periods as averages.
func (b *Bundle) addCPU(samples []cpuSample, now time.Time) {
	line := func(values []*float64) []series { return []series{{"CPU", values, "teal"}} }
	labels, values := []string{}, []*float64{}
	last := int64(0)
	for _, s := range samples {
		if s.at > now.Add(-recentSpan).Unix() && s.at <= now.Unix() {
			if last > 0 && s.at-last > gapSeconds {
				labels, values = append(labels, ""), append(values, nil)
			}
			last = s.at
			labels = append(labels, time.Unix(s.at, 0).In(now.Location()).Format("15:04:05"))
			values = append(values, s.pct)
		}
	}
	b.CPU = flow{Labels: labels, Series: line(values), Ranges: []flowRange{{Key: "20m", Label: "20분", Head: headOf(values)}}}
	for _, sp := range spans {
		labels, values := bucketed(samples, now, sp.dur)
		b.CPU.Ranges = append(b.CPU.Ranges, flowRange{sp.key, sp.label, labels, line(values), headOf(values)})
	}
	if b.CPU.Ranges[len(spans)].Head == nil { // no number all day: an empty chart hides
		b.CPU.Labels, b.CPU.Series = []string{}, line([]*float64{})
	}
	for i, r := range b.CPU.Ranges {
		b.Text.Put(text.Path("cpu.ranges", i, "label"), text.M("netwatch.range."+r.Key))
		if r.Head != nil {
			b.Text.Put(text.Path("cpu.ranges", i, "head.label"), text.M("system.head.avg"))
		}
	}
}
