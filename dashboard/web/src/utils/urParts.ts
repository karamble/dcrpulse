// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// A scanned UR code is either complete on its own (ur:type/payload) or one
// part of a series (ur:type/seq-total/payload). Parts numbered above the total
// are repair frames, which the server does not need.
const UR_CODE = /^ur:([a-z0-9-]+)\/(?:(\d+)-(\d+)\/)?[a-z]+$/;

// isUrCode reports whether a scanned text is a UR code or one part of a series.
export const isUrCode = (text: string): boolean => UR_CODE.test(text.trim().toLowerCase());

export interface UrCollection {
  type: string;
  total: number;
  parts: Record<number, string>;
}

// addUrPart adds a scanned text to what was collected. It returns the same
// collection for text that adds nothing, and a new one otherwise; text of
// another type or series starts over.
export const addUrPart = (have: UrCollection | null, text: string): UrCollection | null => {
  const code = text.trim();
  const m = UR_CODE.exec(code.toLowerCase());
  if (!m) return have;
  const type = m[1];
  const seq = m[2] ? Number(m[2]) : 1;
  const total = m[3] ? Number(m[3]) : 1;
  if (seq < 1 || total < 1 || total > 1000) return have;
  const fresh = !have || have.type !== type || have.total !== total;
  if (seq > total) return fresh ? { type, total, parts: {} } : have;
  if (!fresh && have.parts[seq]) return have;
  return { type, total, parts: { ...(fresh ? {} : have.parts), [seq]: code } };
};

export const urPartsHave = (c: UrCollection | null): number => (c ? Object.keys(c.parts).length : 0);

// urPartsText returns the collected parts in order once all are there, as the
// text the import routes take, or null while parts are missing.
export const urPartsText = (c: UrCollection | null): string | null => {
  if (!c || urPartsHave(c) < c.total) return null;
  const out: string[] = [];
  for (let i = 1; i <= c.total; i++) out.push(c.parts[i]);
  return out.join(' ');
};
