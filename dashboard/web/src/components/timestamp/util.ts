// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// fromUnix converts unix seconds to a JS Date (or null when 0/absent).
export function fromUnix(sec?: number): Date | null {
  if (!sec || sec <= 0) return null;
  return new Date(sec * 1000);
}
