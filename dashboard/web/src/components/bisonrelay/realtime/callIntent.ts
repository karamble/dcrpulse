// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// The caller picks an audio or a video call before the call view exists; the
// view reads the choice once when it opens. Answering and joining a room
// never set one, so they start with the camera off.
const intents = new Map<string, boolean>();

export const setStartWithCamera = (rv: string, on: boolean): void => {
  intents.set(rv, on);
};

export const takeStartWithCamera = (rv: string): boolean => {
  const on = intents.get(rv) ?? false;
  intents.delete(rv);
  return on;
};
