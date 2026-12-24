package auth

import (
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/Mohith-c7/quittance/internal/clock"
	"github.com/Mohith-c7/quittance/internal/httpx"
)

const (
	maxBuckets    = 100_000
	sweepInterval = 10 * time.Second
)

// Limiter is a set of token buckets, one per key, in memory.
type Limiter struct {
	clk   clock.Clock
	burst float64
	every time.Duration // The time in which one token returns.

	mu        sync.Mutex
	buckets   map[string]*bucket
	overflow  bucket
	max       int
	lastSweep time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
	// refusing is true from a refused attempt until the next admitted one.
	refusing bool
}

// NewLimiter allows burst attempts at once and then one per interval.
func NewLimiter(clk clock.Clock, burst int, every time.Duration) *Limiter {
	return &Limiter{
		clk: clk, burst: float64(burst), every: every, max: maxBuckets,
		buckets:  map[string]*bucket{},
		overflow: bucket{tokens: float64(burst), at: clk.Now()},
	}
}

// Allow takes a token for key. If there is none it returns the time until there is.
func (l *Limiter) Allow(key string) (retryAfter time.Duration, ok bool) {
	retryAfter, _, ok = l.take(key)
	return retryAfter, ok
}

// take is Allow that also says whether a refused attempt is the first since the last admitted one.
func (l *Limiter) take(key string) (retryAfter time.Duration, first, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= l.max {
			l.sweep(now)
		}
		if len(l.buckets) >= l.max {
			// Someone is using very many keys. New ones share a bucket: evicting others would let the
			// attacker reset them, and more memory would let the attacker exhaust it.
			b = &l.overflow
		} else {
			b = &bucket{tokens: l.burst, at: now}
			l.buckets[key] = b
		}
	}
	l.refill(b, now)
	if b.tokens < 1 {
		first, b.refusing = !b.refusing, true
		return time.Duration(math.Ceil((1 - b.tokens) * float64(l.every))), first, false
	}
	b.tokens--
	b.refusing = false
	return 0, false, true
}

func (l *Limiter) refill(b *bucket, now time.Time) {
	// The clock can be set back; that must not take tokens away.
	if elapsed := now.Sub(b.at); elapsed > 0 {
		b.tokens = min(l.burst, b.tokens+float64(elapsed)/float64(l.every))
	}
	b.at = now
}

// sweep forgets full buckets, which are the same as new ones.
func (l *Limiter) sweep(now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < sweepInterval {
		return
	}
	l.lastSweep = now
	for key, b := range l.buckets {
		if l.refill(b, now); b.tokens >= l.burst {
			delete(l.buckets, key)
		}
	}
}

// AddressKey is the key for a client address. One customer usually controls a whole IPv6 /64.
func AddressKey(ip netip.Addr) string {
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// WriteRateLimited writes the 429 response.
func WriteRateLimited(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retryAfter.Seconds())))))
	httpx.WriteProblem(w, r, http.StatusTooManyRequests, CodeRateLimited, "Too many attempts. Try again later.")
}
