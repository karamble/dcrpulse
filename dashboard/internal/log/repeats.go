// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package log

import (
	"sync"

	"github.com/decred/slog"
)

// Repeats keeps a retry loop's log readable: a failure is a warning the first
// time and whenever its text changes; identical repeats go to debug.
type Repeats struct {
	mu   sync.Mutex
	last string
}

// Failed logs a failure of the loop, keyed by err's text.
func (r *Repeats) Failed(l slog.Logger, err error, format string, args ...any) {
	r.mu.Lock()
	same := r.last == err.Error()
	r.last = err.Error()
	r.mu.Unlock()
	if same {
		l.Debugf(format, args...)
		return
	}
	l.Warnf(format, args...)
}

// Recovered forgets the last failure and reports whether there was one.
func (r *Repeats) Recovered() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	had := r.last != ""
	r.last = ""
	return had
}
