// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// shorten keeps the first head and last tail characters of a hash, address or
// key around a single ellipsis, leaving strings that would not get shorter. A
// tail of 0 keeps the start only.
export const shorten = (s: string, head = 8, tail = head): string =>
  s.length <= head + tail + 1 ? s : `${s.slice(0, head)}…${tail > 0 ? s.slice(-tail) : ''}`;
