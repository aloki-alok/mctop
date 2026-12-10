package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/aloki-alok/mctop/internal/trace"
)

const traceFlushTimeout = 10 * time.Second

func withTraces(ctx context.Context) (context.Context, func()) {
	tr := trace.FromEnv()
	return trace.With(ctx, tr), func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), traceFlushTimeout)
		defer cancel()
		if err := tr.Flush(flushCtx); err != nil {
			fmt.Fprintln(os.Stderr, "mctop: traces:", err)
		}
	}
}
