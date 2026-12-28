// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// A scanned UR code is either complete on its own (ur:type/payload) or one
// frame of a series (ur:type/seq-total/payload). The device shows a series as
// an endless stream: each of its parts once, then frames numbered above the
// part count that mix several parts. Any sufficient set of frames gives the
// whole, and only the server can tell when a set suffices.
const UR_CODE = /^ur:([a-z0-9-]+)\/(?:(\d+)-(\d+)\/)?[a-z]+$/;

// Largest series the server reads, and the frames it takes for one.
const MAX_PARTS = 512;
const MAX_SEQ = 0xffffffff;
const maxFrames = (total: number): number => 4 * total + 32;

// isUrCode reports whether a scanned text is a UR code or one frame of a series.
export const isUrCode = (text: string): boolean => UR_CODE.test(text.trim().toLowerCase());

// UrCollection holds the distinct frames scanned for one resource, by frame
// number. A code that is complete on its own has total 0.
export interface UrCollection {
  type: string;
  total: number;
  frames: Record<number, string>;
}

// addUrPart adds a scanned text to what was collected. It returns the same
// collection for text that adds nothing, and a new one otherwise; a code of
// another type or series starts over, and so does a series that took more
// frames than the server reads for it.
export const addUrPart = (have: UrCollection | null, text: string): UrCollection | null => {
  const code = text.trim();
  const m = UR_CODE.exec(code.toLowerCase());
  if (!m) return have;
  const type = m[1];
  if (!m[2]) return { type, total: 0, frames: { 1: code } };
  const seq = Number(m[2]);
  const total = Number(m[3]);
  if (seq < 1 || seq > MAX_SEQ || total < 1 || total > MAX_PARTS) return have;
  const fresh = !have || have.type !== type || have.total !== total;
  if (!fresh && have.frames[seq]) return have;
  if (fresh || urPartsHave(have) >= maxFrames(total)) return { type, total, frames: { [seq]: code } };
  return { type, total, frames: { ...have.frames, [seq]: code } };
};

export const urPartsHave = (c: UrCollection | null): number => (c ? Object.keys(c.frames).length : 0);

// urIsSingle reports a code that is complete on its own.
export const urIsSingle = (c: UrCollection | null): boolean => !!c && c.total === 0;

// urParts returns the collected frames by frame number, as scanned.
export const urParts = (c: UrCollection | null): string[] =>
  c
    ? Object.keys(c.frames)
        .map(Number)
        .sort((a, b) => a - b)
        .map((seq) => c.frames[seq])
    : [];

// urPartsText returns the collected frames as the text the import routes
// take. Whether they suffice is the server's answer, not decided here.
export const urPartsText = (c: UrCollection | null): string => urParts(c).join(' ');
