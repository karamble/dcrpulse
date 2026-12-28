// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"errors"
	"fmt"

	"github.com/karamble/dcrairgap/ur"
)

// Bounds on the scanned codes taken for one progress question: more than the
// decoder accepts for its largest series, and longer than its largest frame.
const (
	MaxURProgressParts = 2100
	maxURCodeLen       = 4096
)

// ErrURParts marks scanned codes that cannot belong to one resource.
var ErrURParts = errors.New("the scanned codes do not form one code")

// URProgress reports how far the scanned UR codes get toward one resource,
// from 0 to 1, and whether they complete it.
func URProgress(parts []string) (fraction float64, complete bool, err error) {
	if len(parts) == 0 || len(parts) > MaxURProgressParts {
		return 0, false, fmt.Errorf("%w: %d codes", ErrURParts, len(parts))
	}
	var d ur.Decoder
	for _, p := range parts {
		if len(p) > maxURCodeLen {
			return 0, false, fmt.Errorf("%w: code too long", ErrURParts)
		}
		done, err := d.Receive(p)
		if err != nil {
			return 0, false, fmt.Errorf("%w: %v", ErrURParts, err)
		}
		if done {
			return 1, true, nil
		}
	}
	return d.Progress(), false, nil
}
