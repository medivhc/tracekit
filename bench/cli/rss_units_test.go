package main

import "testing"

func TestRusagePeakRSSKBUnits(t *testing.T) {
	cases := []struct {
		goos   string
		maxrss int64
		want   int64
	}{
		{"linux", 4096, 4096},
		{"android", 4096, 4096},
		{"darwin", 8 << 20, 8192}, // Darwin ru_maxrss is bytes, not KiB.
		{"darwin", 0, 0},
		{"linux", -1, 0},
	}
	for _, tc := range cases {
		if got := rusagePeakRSSKB(tc.goos, tc.maxrss); got != tc.want {
			t.Errorf("rusagePeakRSSKB(%q, %d) = %d, want %d",
				tc.goos, tc.maxrss, got, tc.want)
		}
	}
}
