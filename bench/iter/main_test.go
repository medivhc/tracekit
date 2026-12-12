package main

import (
	"testing"
	"time"
)

func TestFilteredCount(t *testing.T) {
	if got := filteredCount(20_000); got != 2_000 {
		t.Fatalf("filteredCount(20000) = %d, want 2000", got)
	}
}

func TestMedian(t *testing.T) {
	got := median([]time.Duration{3, 1, 2})
	if got != 2 {
		t.Fatalf("median = %v, want 2", got)
	}
}
