package packs

import (
	"fmt"
	"runtime"
	"runtime/metrics"
	"testing"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
)

// peakHeap runs fn and returns the most memory that live and dead objects took meanwhile, beyond what was there before.
func peakHeap(fn func()) uint64 {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	read := func() uint64 { metrics.Read(sample); return sample[0].Value.Uint64() }
	runtime.GC()
	before, peak := read(), uint64(0)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			peak = max(peak, read())
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	fn()
	close(stop)
	<-stopped
	return peak - min(peak, before)
}

// BenchmarkPack measures what a pack costs the server, with the database on the same machine:
//
//	go test ./internal/packs -run '^$' -bench Pack -benchtime 3x
//
// The ledger is that of an honest server: cases that are reproduced, fixed and closed after three clean runs.
func BenchmarkPack(b *testing.B) {
	for _, n := range []int{1250, 5000} {
		l := evidencetest.NewReady(b, "bench")
		for i := 0; len(l.Entries) < n; i++ {
			c := l.NewCase(evidencetest.PortCheck(fmt.Sprintf("h%d.example.com", i), `{"port":5432}`))
			c.Reproduce(evidencetest.E, evidencetest.E, evidencetest.E)
			c.ClaimFix()
			c.VerifyClean(3)
			c.Close()
		}
		e := newEnvWith(b, l)
		lastDay := e.timeOf(uint64(len(l.Entries))).Add(-24 * time.Hour)
		for _, from := range []struct {
			name string
			at   time.Time
		}{{"all", always[0]}, {"last day", lastDay}} {
			var p Pack
			b.Run(fmt.Sprintf("create/%d/%s", n, from.name), func(b *testing.B) {
				var peak uint64
				for b.Loop() {
					peak = max(peak, peakHeap(func() {
						var err error
						if p, err = e.create(b.Context(), e.caller, from.at, always[1]); err != nil {
							b.Fatal(err)
						}
					}))
				}
				report(b, p, peak)
			})
			b.Run(fmt.Sprintf("download/%d/%s", n, from.name), func(b *testing.B) {
				var peak uint64
				for b.Loop() {
					peak = max(peak, peakHeap(func() {
						if _, _, err := e.open(b.Context(), e.caller, p.ID); err != nil {
							b.Fatal(err)
						}
					}))
				}
				report(b, p, peak)
			})
		}
		// How long others cannot append.
		b.Run(fmt.Sprintf("lock/%d", n), func(b *testing.B) {
			for b.Loop() {
				if _, err := e.fix(b.Context(), e.caller, always[0], always[1]); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func report(b *testing.B, p Pack, peak uint64) {
	b.ReportMetric(float64(p.ToEntry-p.FromEntry+1), "entries")
	b.ReportMetric(float64(p.Observations), "observations")
	b.ReportMetric(float64(p.Size)/(1<<20), "MiB")
	b.ReportMetric(float64(peak)/(1<<20), "MiB-peak-heap")
}
