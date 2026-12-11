// Command sdk-minimal is the smallest production-shaped tracekitx program:
// three lines to initialize, one line per event, one deferred Close.
//
//	go run ./example/sdk-minimal -dir ./out
//	tracekit query --dir ./out --event 'job.*'
package main

import (
	"flag"
	"log"
	"time"

	"medivhc/tracekit/sdk/go/tracekitx"
)

func main() {
	dir := flag.String("dir", "./out", "NDJSON segment directory")
	service := flag.String("service", "sdk-minimal", "service name for the root span")
	flag.Parse()
	if err := run(*service, *dir); err != nil {
		log.Fatalf("sdk-minimal: %v", err)
	}
}

func run(service, dir string) error {
	rt, err := tracekitx.New(service, dir)
	if err != nil {
		return err
	}
	defer rt.Close()

	rt.Info("lifecycle.start", tracekitx.Str("service", service))
	for i := 0; i < 3; i++ {
		start := time.Now()
		rt.Info("job.process",
			tracekitx.Int("job", int64(i)),
			tracekitx.Dur("dur", time.Since(start)),
		)
	}
	rt.Warn("queue.retry",
		tracekitx.Str("queue", "outbound"),
		tracekitx.Int("attempt", 1),
	)
	rt.Info("lifecycle.stop")
	return nil
}
