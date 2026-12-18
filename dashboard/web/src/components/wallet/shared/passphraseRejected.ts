// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// passphraseRejected reports a refused wallet passphrase. Only that keeps the
// passphrase dialog open; any other failure closes it and shows on the page.
export const passphraseRejected = (e: unknown): boolean =>
  (e as { response?: { status?: number } } | null)?.response?.status === 401;
