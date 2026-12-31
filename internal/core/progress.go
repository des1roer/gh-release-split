package core

import (
	"fmt"
	"io"
	"time"
)

func labelFor(index, count int, name string) string {
	return fmt.Sprintf("[%d/%d] %s", index+1, count, name)
}

type progressReader struct {
	r       io.Reader
	total   int64
	done    int64
	label   string
	shown   int64
	started time.Time
	report  ProgressFunc
}

func newProgress(r io.Reader, total int64, label string, report ProgressFunc) *progressReader {
	if report == nil {
		report = func(string, int64, int64, time.Duration) {}
	}
	return &progressReader{r: r, total: total, label: label, shown: -1, started: time.Now(), report: report}
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	percent := int64(100)
	if p.total > 0 {
		percent = p.done * 100 / p.total
	}
	if percent != p.shown || err != nil {
		p.shown = percent
		p.report(p.label, p.done, p.total, time.Since(p.started))
	}
	return n, err
}

// HumanSize formats a byte count as e.g. "1.5 GiB".
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value, exp := float64(n)/unit, 0
	for value >= unit && exp < 3 {
		value /= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", value, "KMGT"[exp])
}
