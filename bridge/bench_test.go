package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"medivhc/tracekit"
)

const benchLines = 20000

func benchSource(b *testing.B) (string, int64) {
	b.Helper()
	dir := b.TempDir()
	path := filepath.Join(dir, "tracekit-bench.ndjson")
	var buf strings.Builder
	for i := 0; i < benchLines; i++ {
		level := "info"
		if i%10 == 0 {
			level = "warn"
		}
		buf.WriteString(wireLine(int64(1000+i), level, "bench.event",
			fmt.Sprintf(`"queue":"inbound","len":%d`, i)))
		buf.WriteByte('\n')
	}
	data := []byte(buf.String())
	if err := os.WriteFile(path, data, 0o644); err != nil {
		b.Fatal(err)
	}
	return path, int64(len(data))
}

// BenchmarkSync measures a cold ingest of 20k NDJSON events into a fresh
// SQLite database: parse, batch-insert and persist the source offset.
func BenchmarkSync(b *testing.B) {
	src, size := benchSource(b)
	tmp := b.TempDir()
	b.ReportAllocs()
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		db := filepath.Join(tmp, fmt.Sprintf("sync-%d.db", i))
		store, err := Open(db)
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		res, err := store.Sync(src, SyncOptions{})
		b.StopTimer()
		store.Close()
		if err != nil {
			b.Fatal(err)
		}
		if res.Inserted != benchLines {
			b.Fatalf("inserted = %d", res.Inserted)
		}
		b.StartTimer()
	}
}

func benchStore(b *testing.B) *Store {
	b.Helper()
	src, _ := benchSource(b)
	store, err := Open(filepath.Join(b.TempDir(), "query.db"))
	if err != nil {
		b.Fatal(err)
	}
	if res, err := store.Sync(src, SyncOptions{}); err != nil || res.Inserted != benchLines {
		b.Fatalf("seed sync = %+v, %v", res, err)
	}
	b.Cleanup(func() { store.Close() })
	return store
}

// BenchmarkBridgeQueryAll streams every stored event back through the SQLite
// and JSON decode path.
func BenchmarkBridgeQueryAll(b *testing.B) {
	store := benchStore(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(tracekit.QueryFilter{}, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != benchLines {
			b.Fatalf("matched = %d", n)
		}
	}
}

// BenchmarkBridgeQueryFiltered exercises the indexed pre-filter (level) plus
// the shared MatchEvent pass.
func BenchmarkBridgeQueryFiltered(b *testing.B) {
	store := benchStore(b)
	warn := tracekit.LevelWarn
	f := tracekit.QueryFilter{MinLevel: &warn, Event: "bench.*"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := store.Query(f, func(Row) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
		if n != benchLines/10 {
			b.Fatalf("matched = %d", n)
		}
	}
}
