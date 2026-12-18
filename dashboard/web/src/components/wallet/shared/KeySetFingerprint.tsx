// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';

// KeySetFingerprint shows the key set's 16 words in four groups of four, the
// way they are read aloud. A group wraps to two rows on narrow screens.
export const KeySetFingerprint = ({ words, note }: { words: string[]; note?: ReactNode }) => {
  const groups: string[][] = [];
  for (let i = 0; i < words.length; i += 4) groups.push(words.slice(i, i + 4));
  return (
    <div className="space-y-2">
      <p className="text-sm font-medium">16-word fingerprint</p>
      <div className="space-y-2">
        {groups.map((group, gi) => (
          <ol key={gi} start={gi * 4 + 1} className="grid grid-cols-2 lg:grid-cols-4 gap-2">
            {group.map((word, wi) => (
              <li
                key={wi}
                className="flex items-baseline gap-2 min-w-0 px-2 py-1 rounded-md bg-background/40 border border-border/40"
              >
                <span className="text-[10px] text-muted-foreground w-4 text-right shrink-0">{gi * 4 + wi + 1}</span>
                <span className="font-mono text-sm break-words min-w-0">{word}</span>
              </li>
            ))}
          </ol>
        ))}
      </div>
      {note && <p className="text-xs text-muted-foreground">{note}</p>}
    </div>
  );
};
