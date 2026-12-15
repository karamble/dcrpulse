// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// toYMD formats a date as YYYY-MM-DD (ISO 8601 date) in local time. It accepts
// a Date or a millisecond epoch so call sites can pass either.
export const toYMD = (d: Date | number): string => {
  const dt = typeof d === 'number' ? new Date(d) : d;
  const y = dt.getFullYear();
  const m = String(dt.getMonth() + 1).padStart(2, '0');
  const day = String(dt.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
};

// toYMDTime formats a date as YYYY-MM-DD HH:MM (24-hour) in local time.
export const toYMDTime = (d: Date | number): string => {
  const dt = typeof d === 'number' ? new Date(d) : d;
  const hh = String(dt.getHours()).padStart(2, '0');
  const mm = String(dt.getMinutes()).padStart(2, '0');
  return `${toYMD(dt)} ${hh}:${mm}`;
};

export interface TimeAgoOptions {
  // maxDays: after this many days print the date; Infinity keeps "Nd ago".
  maxDays?: number;
  // compact drops "ago" and shows seconds: "5s", "3m", "2h", "4d".
  compact?: boolean;
  // empty is returned for a missing, invalid or non-positive time.
  empty?: string;
}

// timeAgo renders a relative time ("just now", "5m ago", "3h ago"), falling
// back to the date after maxDays (a week by default).
export const timeAgo = (d: Date | number | string, opts: TimeAgoOptions = {}): string => {
  const { maxDays = 7, compact = false, empty = '-' } = opts;
  const t =
    typeof d === 'string' ? new Date(d).getTime() : typeof d === 'number' ? d : d.getTime();
  if (!Number.isFinite(t) || t <= 0) return empty;
  const s = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (s >= maxDays * 86400) return toYMD(t);
  const suffix = compact ? '' : ' ago';
  if (s < 60) return compact ? `${s}s` : 'just now';
  if (s < 3600) return `${Math.floor(s / 60)}m${suffix}`;
  if (s < 86400) return `${Math.floor(s / 3600)}h${suffix}`;
  return `${Math.floor(s / 86400)}d${suffix}`;
};
