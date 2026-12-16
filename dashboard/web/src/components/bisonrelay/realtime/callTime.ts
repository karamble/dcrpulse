// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

const pad = (n: number) => String(n).padStart(2, '0');

// callTime says when a call came in: the clock time today, date and time on
// an earlier day.
export const callTime = (ms: number, now = Date.now()): string => {
  const d = new Date(ms);
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  if (new Date(now).toDateString() === d.toDateString()) return hm;
  return `${d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })} ${hm}`;
};
