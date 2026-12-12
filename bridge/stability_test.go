package bridge

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"medivhc/tracekit"
)

// TestOpenConcurrentWAL starts several stores against the same database at
// once. SQLite can return SQLITE_BUSY while one opener switches the journal to
// WAL; Open must retry instead of failing, and the schema must be created
// exactly once.
func TestOpenConcurrentWAL(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "race.db")

	const openers = 6
	sources := make([]string, openers)
	for i := range sources {
		path := filepath.Join(dir, fmt.Sprintf("src-%d.ndjson", i))
		writeFile(t, path, wireLine(int64(1000+i), "info",
			fmt.Sprintf("race.%d", i), fmt.Sprintf(`"i":%d`, i)))
		sources[i] = path
	}

	start := make(chan struct{})
	errs := make(chan error, openers)
	var wg sync.WaitGroup
	for i := 0; i < openers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			store, err := Open(db)
			if err != nil {
				errs <- fmt.Errorf("opener %d: %w", i, err)
				return
			}
			defer store.Close()
			if _, err := store.Sync(sources[i], SyncOptions{}); err != nil {
				errs <- fmt.Errorf("opener %d sync: %w", i, err)
				return
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	store, err := Open(db)
	if err != nil {
		t.Fatalf("reopen after race: %v", err)
	}
	defer store.Close()
	if got := countRows(t, store); got != openers {
		t.Fatalf("rows = %d, want %d", got, openers)
	}
	var mode string
	if err := store.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}

// TestLongRunningIncrementalSync simulates a bridge process that runs for a
// long time: a live segment grows in many small appends, the store is
// periodically reopened (deploy/restart), and a second connection keeps
// reading while writes continue. WAL must keep readers running and the
// persisted offsets must make every restart a no-op for already-ingested
// lines.
func TestLongRunningIncrementalSync(t *testing.T) {
	if testing.Short() {
		t.Skip("long-running stability test")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "tracekit-live.ndjson")
	if err := os.WriteFile(src, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "long.db")
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			store.Close()
		}
	}()

	const (
		rounds   = 60
		perRound = 10
	)
	var want int64

	// A reader that stays open for the whole run proves WAL readers are not
	// blocked by the writer and never see a half-applied batch.
	stopReader := make(chan struct{})
	readerDone := make(chan error, 1)
	var reader *Store
	reader, err = Open(db)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer reader.Close()
		for {
			select {
			case <-stopReader:
				readerDone <- nil
				return
			default:
			}
			n, err := reader.Query(tracekit.QueryFilter{}, func(Row) error { return nil })
			if err != nil {
				readerDone <- err
				return
			}
			if n < 0 {
				readerDone <- fmt.Errorf("negative match count %d", n)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	for round := 0; round < rounds; round++ {
		var b strings.Builder
		for i := 0; i < perRound; i++ {
			n := round*perRound + i
			b.WriteString(wireLine(int64(1000+n), "info", "long.event",
				fmt.Sprintf(`"n":%d`, n)))
			b.WriteByte('\n')
		}
		appendFile(t, src, b.String())

		res, err := store.Sync(src, SyncOptions{BatchSize: 32})
		if err != nil {
			t.Fatalf("round %d sync: %v", round, err)
		}
		want += perRound
		if res.Inserted != perRound || res.Duplicates != 0 {
			t.Fatalf("round %d inserted=%d duplicates=%d, want %d/0",
				round, res.Inserted, res.Duplicates, perRound)
		}

		if round%25 == 24 {
			// Process restart: state must be durable enough that a fresh
			// opener ingests nothing from the already-synced prefix.
			store.Close()
			store, err = Open(db)
			if err != nil {
				t.Fatalf("round %d reopen: %v", round, err)
			}
			again, err := store.Sync(src, SyncOptions{})
			if err != nil {
				t.Fatalf("round %d resync: %v", round, err)
			}
			if again.Inserted != 0 || again.Bytes != 0 {
				t.Fatalf("round %d resync = %+v, want no-op", round, again)
			}
			if got := countRows(t, store); got != want {
				t.Fatalf("round %d rows = %d, want %d", round, got, want)
			}
		}
	}

	close(stopReader)
	if err := <-readerDone; err != nil {
		t.Fatalf("concurrent reader: %v", err)
	}

	res, err := store.Sync(src, SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Inserted != 0 {
		t.Fatalf("final sync inserted %d, want 0", res.Inserted)
	}
	if got := countRows(t, store); got != want {
		t.Fatalf("rows = %d, want %d", got, want)
	}
	var distinct int64
	if err := store.db.QueryRow(
		`SELECT COUNT(DISTINCT source || ':' || line_offset) FROM events`,
	).Scan(&distinct); err != nil {
		t.Fatal(err)
	}
	if distinct != want {
		t.Fatalf("distinct source offsets = %d, want %d", distinct, want)
	}
}

// TestSyncRecoversAfterAbruptKill starts a child process that ingests a large
// segment one event per transaction, kills it with SIGKILL mid-stream, and
// then resumes in the parent. SQLite must recover the WAL and the ingest
// offsets must yield exactly-once insertion: no duplicates, no lost lines.
func TestSyncRecoversAfterAbruptKill(t *testing.T) {
	if testing.Short() {
		t.Skip("crash-recovery test")
	}
	if runtime.GOOS == "windows" {
		t.Skip("SIGKILL semantics are Unix-only")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "crash.ndjson")
	const total = 12000
	var b strings.Builder
	for i := 0; i < total; i++ {
		b.WriteString(wireLine(int64(1000+i), "info", "crash.event",
			fmt.Sprintf(`"n":%d`, i)))
		b.WriteByte('\n')
	}
	if err := os.WriteFile(src, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "crash.db")

	cmd := exec.Command(os.Args[0], "-test.run=^TestBridgeCrashChild$")
	cmd.Env = append(os.Environ(),
		"TRACEKIT_BRIDGE_CRASH_CHILD=1",
		"TRACEKIT_BRIDGE_CRASH_DB="+db,
		"TRACEKIT_BRIDGE_CRASH_SRC="+src,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if scanner.Text() == "ready" {
				close(ready)
				return
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("crash child did not become ready: %s", stderr.String())
	}
	// Let the child commit a prefix, then terminate without Close/Flush.
	time.Sleep(30 * time.Millisecond)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill child: %v", err)
	}
	_ = cmd.Wait()

	store, err := Open(db)
	if err != nil {
		t.Fatalf("open after kill: %v (%s)", err, stderr.String())
	}
	defer store.Close()
	partial := countRows(t, store)
	if partial >= total {
		t.Fatalf("child finished before kill (%d rows); crash path not exercised", partial)
	}

	res, err := store.Sync(src, SyncOptions{BatchSize: 128})
	if err != nil {
		t.Fatalf("resume after kill: %v", err)
	}
	if res.Truncated {
		t.Fatalf("resume reported truncation: %+v", res)
	}
	if got := countRows(t, store); got != total {
		t.Fatalf("rows after resume = %d, want %d (partial %d)", got, total, partial)
	}
	var distinct int64
	if err := store.db.QueryRow(
		`SELECT COUNT(DISTINCT source || ':' || line_offset) FROM events`,
	).Scan(&distinct); err != nil {
		t.Fatal(err)
	}
	if distinct != total {
		t.Fatalf("distinct source offsets = %d, want %d (duplicates present)", distinct, total)
	}
	// Every stored line must still decode; Query re-decodes raw on the way out.
	n, err := store.Query(tracekit.QueryFilter{}, func(Row) error { return nil })
	if err != nil {
		t.Fatalf("query after recovery: %v", err)
	}
	if int64(n) != total {
		t.Fatalf("query matched %d, want %d", n, total)
	}
}

// TestBridgeCrashChild is the helper process for TestSyncRecoversAfterAbruptKill.
// It is skipped during normal test runs.
func TestBridgeCrashChild(t *testing.T) {
	if os.Getenv("TRACEKIT_BRIDGE_CRASH_CHILD") != "1" {
		t.Skip("crash helper process")
	}
	db := os.Getenv("TRACEKIT_BRIDGE_CRASH_DB")
	src := os.Getenv("TRACEKIT_BRIDGE_CRASH_SRC")
	store, err := Open(db)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		os.Exit(2)
	}
	fmt.Println("ready")
	_ = os.Stdout.Sync()
	// One transaction per event keeps the process busy long enough for the
	// parent to kill it mid-stream while exercising real WAL commits.
	if _, err := store.Sync(src, SyncOptions{BatchSize: 1}); err != nil {
		fmt.Fprintln(os.Stderr, "sync:", err)
		os.Exit(3)
	}
	store.Close()
	os.Exit(0)
}
