package schedule

import (
	"testing"
	"time"
)

func TestDue(t *testing.T) {
	s := New(time.Hour, true, func() error { return nil })
	now := time.Now().UTC()
	if s.Due(now) {
		t.Fatal("should not be due immediately")
	}
	if !s.Due(now.Add(2 * time.Hour)) {
		t.Fatal("should be due after interval")
	}
	s.Update(0, false)
	if s.Due(now.Add(2 * time.Hour)) {
		t.Fatal("disabled schedule should not be due")
	}
}
