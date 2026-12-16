// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Amounts arrive from the backend as DCR numbers; these only format them.
export const fmtDcr = (v: number): string => v.toFixed(8);

export const fmtDcrTrim = (v: number): string => v.toFixed(8).replace(/\.?0+$/, '');

export const plural = (n: number, noun: string): string => `${n} ${noun}${n === 1 ? '' : 's'}`;

// clockTime formats unix seconds as local HH:MM.
export const clockTime = (unix: number): string =>
  new Date(unix * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

// roundTime is clockTime with a weekday prefix when the round is not from today.
export const roundTime = (unix: number, nowMs: number): string => {
  const d = new Date(unix * 1000);
  if (d.toDateString() === new Date(nowMs).toDateString()) return clockTime(unix);
  return `${d.toLocaleDateString([], { weekday: 'short' })} ${clockTime(unix)}`;
};

const pad2 = (n: number): string => String(n).padStart(2, '0');

// countdown formats whole seconds as m:ss, or h:mm:ss from an hour up.
export const countdown = (secs: number): string => {
  const h = Math.floor(secs / 3600);
  const m = Math.floor((secs % 3600) / 60);
  const s = secs % 60;
  return h > 0 ? `${h}:${pad2(m)}:${pad2(s)}` : `${m}:${pad2(s)}`;
};

// spokenCountdown is countdown for screen readers.
export const spokenCountdown = (secs: number): string => {
  const m = Math.floor(secs / 60);
  const s = secs % 60;
  if (m === 0) return plural(s, 'second');
  return s === 0 ? plural(m, 'minute') : `${plural(m, 'minute')} ${plural(s, 'second')}`;
};

export const shortHash = (h: string): string => (h.length > 16 ? `${h.slice(0, 8)}…${h.slice(-8)}` : h);
