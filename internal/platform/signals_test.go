package platform

import (
	"os"
	"testing"
)

func TestSignalsAlwaysIncludeInterrupt(t *testing.T) {
	signals := Signals()
	if len(signals) == 0 {
		t.Fatal("Signals returned no signals")
	}
	for _, sig := range signals {
		if sig == os.Interrupt {
			return
		}
	}
	t.Fatalf("Signals = %v, want os.Interrupt", signals)
}
