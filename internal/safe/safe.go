// Package safe keeps one bad goroutine from taking down a show.
//
// show-mapper runs in front of an audience: a panic anywhere (a connector
// callback firing on a native driver thread, a config reload racing an event,
// a JSON marshal of a value from user config, ...) must degrade to a logged
// error and a reconnect/retry - never to a dead process.
//
// The helpers here are deliberately tiny: they wrap a func call in a recover,
// log what panicked (with the stack, so it is fixable) and optionally turn the
// panic into an error the caller can act on.
package safe

import (
	"fmt"
	"log/slog"
	"runtime/debug"
)

// Recover is meant to be deferred directly:
//
//	defer safe.Recover(log, "midi callback")
//
// If the deferred call sees a panic it logs it. Without a panic it does
// nothing, so it is safe to use on hot paths (it costs one defer).
func Recover(log *slog.Logger, what string) {
	if r := recover(); r != nil {
		Report(log, what, r)
	}
}

// Report logs a recovered panic value plus the stack of the panicking
// goroutine. Exposed for callers that already have the panic value (e.g. a
// deferred closure that also has cleanup to do).
func Report(log *slog.Logger, what string, r any) {
	if log == nil {
		log = slog.Default()
	}
	log.Error("recovered panic", "where", what, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
}

// Go runs fn in a new goroutine and recovers panics inside it. Use this
// instead of a bare `go func()` whenever the goroutine is not already
// supervised by something that recovers (conductor instances, HTTP handlers).
func Go(log *slog.Logger, what string, fn func()) {
	go func() {
		defer Recover(log, what)
		fn()
	}()
}

// Result runs fn, converting a panic into an error. Named return values are
// required so the deferred recover can set the error.
func Result(log *slog.Logger, what string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			Report(log, what, r)
			err = fmt.Errorf("%s panicked: %v", what, r)
		}
	}()
	return fn()
}

// ValueOK runs fn, reporting false when it panicked. Prefer this over Value
// when the zero value is indistinguishable from a real result.
func ValueOK[T any](log *slog.Logger, what string, fn func() T) (v T, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			Report(log, what, r)
			var zero T
			v, ok = zero, false
		}
	}()
	return fn(), true
}

// Value runs fn, converting a panic into the zero value (plus a log line).
func Value[T any](log *slog.Logger, what string, fn func() T) (v T) {
	defer func() {
		if r := recover(); r != nil {
			Report(log, what, r)
			var zero T
			v = zero
		}
	}()
	return fn()
}
