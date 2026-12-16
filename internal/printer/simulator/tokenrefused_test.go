package simulator_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prusa3d/prusa-connect/internal/printer/simulator"
)

// lockedBuffer is a log sink the printer's goroutines may write to while the
// test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// A printer whose saved token the server no longer knows redials for ever.
// It warns once, at the default level and with its serial, so a person sees
// why it never connects; the redials after that stay at debug.
func TestRun_refusedTokenWarnsOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		host := newHost(t)
		defer host.stop()

		host.refuseTokens = true

		var logs lockedBuffer

		printer, err := simulator.New(simulator.Config{
			Model:          "MK4S",
			Serial:         "STALE1-0000",
			BaseURL:        host.baseURL(),
			Dial:           host.dial,
			IdlePeriod:     time.Hour,
			ReconnectDelay: time.Second,
			Logger:         slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo})),
		})
		if err != nil {
			t.Fatalf("new printer: %v", err)
		}

		printer.SetToken("a-token-the-server-does-not-know")

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)

		go func() { done <- printer.Run(ctx) }()

		// Five redials, in the bubble's virtual time.
		time.Sleep(5 * time.Second)
		cancel()

		if runErr := <-done; runErr != nil && !errors.Is(runErr, context.Canceled) {
			t.Fatalf("run: %v", runErr)
		}

		out := logs.String()
		if got := strings.Count(out, "level=WARN"); got != 1 {
			t.Fatalf("%d warnings over five refused dials, want 1:\n%s", got, out)
		}

		if !strings.Contains(out, "refused the simulated printer's token") ||
			!strings.Contains(out, "serial=STALE1-0000") {
			t.Fatalf("the warning does not say what was refused, or for which printer:\n%s", out)
		}
	})
}
