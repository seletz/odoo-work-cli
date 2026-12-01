package day

import "testing"

func TestHHMM(t *testing.T) {
	tests := []struct {
		hours float64
		want  string
	}{
		{0, "0:00"},
		{1.5, "1:30"},
		{-0.25, "-0:15"},
		{-1.5, "-1:30"},
		{1.9999, "2:00"},
		// Float noise of a sum must not print as "-0:00".
		{-1e-12, "0:00"},
	}
	for _, tt := range tests {
		if got := hhmm(tt.hours); got != tt.want {
			t.Errorf("hhmm(%v) = %q, want %q", tt.hours, got, tt.want)
		}
	}
}
