package clock

import (
	"testing"
	"time"
)

func TestFakeAdvance(t *testing.T) {
	sun := time.Date(2026, 12, 20, 2, 0, 0, 0, time.Local)
	c := NewFake(sun)
	if c.Now().Weekday() != time.Sunday {
		t.Fatalf("expected Sunday, got %v", c.Now().Weekday())
	}
	c.Advance(23 * time.Hour)
	if got := c.Now().Weekday(); got != time.Monday {
		t.Fatalf("expected Monday after 23h, got %v", got)
	}
	c.Set(sun)
	if !c.Now().Equal(sun) {
		t.Fatalf("Set did not reset time")
	}
}

func TestRealIsClose(t *testing.T) {
	var c Clock = Real{}
	if d := time.Since(c.Now()); d < 0 || d > time.Second {
		t.Fatalf("real clock off by %v", d)
	}
}
