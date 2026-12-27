package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"agentgate/replay"
)

func cmdReplay(args []string) error {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	mode := fs.String("mode", "replay", "record | replay | replay-or-record")
	cassette := fs.String("cassette", "tools.jsonl", "cassette file")
	upstream := fs.String("upstream", "", "real tool server (record modes)")
	addr := fs.String("addr", "127.0.0.1:8181", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// An unknown name must not fall through to the zero Mode (Record), which
	// would call the upstream and overwrite the cassette on exit.
	m, ok := map[string]replay.Mode{"record": replay.Record, "replay": replay.Replay, "replay-or-record": replay.ReplayOrRecord}[*mode]
	if !ok {
		return fmt.Errorf("replay: unknown -mode %q (want record, replay or replay-or-record)", *mode)
	}
	if m != replay.Replay && *upstream == "" {
		return fmt.Errorf("replay: -mode %s needs -upstream", *mode)
	}
	c := replay.New(m)
	// A cassette that cannot be read is an error in every mode: going on without
	// it would overwrite it on exit.
	switch l, err := replay.Load(*cassette, m); {
	case err == nil && m == replay.Record:
		// replay serves the oldest answer first, so new ones would never be seen
		return fmt.Errorf("replay: %s exists; record to a new file", *cassette)
	case err == nil:
		c = l
	case m == replay.Replay || !errors.Is(err, os.ErrNotExist):
		return err
	}
	srv := &http.Server{Addr: *addr, Handler: &replay.Proxy{C: c, Upstream: *upstream}, ReadHeaderTimeout: 10 * time.Second}
	saved := make(chan error, 1)
	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
		<-ch
		// finish the calls in progress first, so that they are in the cassette
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		var err error
		if m != replay.Replay {
			err = c.Save(*cassette)
		}
		log.Printf("hits=%d misses=%d", c.Hits, c.Misses)
		saved <- err
	}()
	log.Printf("tool %s proxy on %s", *mode, *addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return <-saved
}
