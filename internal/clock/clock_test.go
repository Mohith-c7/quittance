package clock

import (
	"testing"
	"time"
)

var (
	_ Clock = Real{}
	_ Clock = (*Fake)(nil)
)

func TestRealIsUTC(t *testing.T) {
	before := time.Now()
	got := Real{}.Now()
	if got.Location() != time.UTC {
		t.Errorf("location = %v, want UTC", got.Location())
	}
	if got.Before(before) || got.After(time.Now()) {
		t.Errorf("Now() = %v is outside the interval in which it was called", got)
	}
}

func TestFakeMovesOnlyWhenTold(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("IST", 5*3600+1800))
	f := NewFake(start)
	if got := f.Now(); !got.Equal(start) || got.Location() != time.UTC {
		t.Fatalf("Now() = %v, want %v in UTC", got, start)
	}
	f.Advance(90 * time.Minute)
	if want := start.Add(90 * time.Minute); !f.Now().Equal(want) {
		t.Errorf("after Advance: %v, want %v", f.Now(), want)
	}
	past := start.Add(-time.Hour)
	f.Set(past)
	if !f.Now().Equal(past) {
		t.Errorf("after Set: %v, want %v", f.Now(), past)
	}
}
