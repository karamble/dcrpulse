// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

export const INCOMING_RING = '/sounds/call-incoming.mp3';
export const OUTGOING_RINGBACK = '/sounds/call-ringback.mp3';

// startRinger plays one short sound now and again every periodMs until the
// returned stop is called. The files hold a single ring; the pause between
// rings comes from here, which keeps them tiny and hides mp3's edge padding.
export const startRinger = (src: string, periodMs: number): (() => void) => {
  const audio = new Audio(src);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const ring = () => {
    // A tab nobody has clicked yet may not play sound; the call card and
    // the desktop notification still show the call.
    void audio.play()?.catch(() => undefined);
    timer = setTimeout(ring, periodMs);
  };
  ring();
  return () => {
    clearTimeout(timer);
    audio.pause();
  };
};
