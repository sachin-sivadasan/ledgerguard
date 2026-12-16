package logging

import (
	"context"
	"fmt"
	"runtime/debug"

	"go.uber.org/zap"
)

// Recover stops a panic in a detached goroutine and records it as one structured,
// correlated log line. Use it as the FIRST statement of every `go func()`:
//
//	go func() {
//	    defer logging.Recover(ctx, "sync-service")
//	    ...
//	}()
//
// Why this exists: HTTP recovery middleware does NOT cover goroutines it did not
// spawn. An unrecovered panic in a detached goroutine unwinds past it and takes the
// whole process down, leaving only a raw runtime traceback on stderr — not JSON, no
// request_id, and gone with the container. That is an availability bug wearing a
// logging bug's clothes.
//
// It lives in the logging package, not the HTTP layer, so application/ and
// infrastructure/ can call it without inverting the dependency rule (CLAUDE.md §3).
//
// name identifies the goroutine in logs; make it greppable (e.g. "queue-recovery").
// Correlation fields (request_id, job_id, …) are inherited from ctx when present.
func Recover(ctx context.Context, name string) {
	r := recover()
	if r == nil {
		return
	}
	FromContext(ctx).Error("panic recovered in goroutine",
		zap.String("goroutine", name),
		zap.String("panic", fmt.Sprint(r)),
		zap.String("stack", string(debug.Stack())),
	)
}
