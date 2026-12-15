// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useRef, useState } from 'react';

// useClipboard copies text and remembers which key was copied last for
// resetMs, so a button can show a check. navigator.clipboard exists only in a
// secure context (https or localhost); without it copy reports false.
export const useClipboard = (resetMs = 1500) => {
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => () => window.clearTimeout(timer.current), []);

  const copy = useCallback(
    async (text: string, key = 'default'): Promise<boolean> => {
      try {
        await navigator.clipboard.writeText(text);
      } catch {
        return false;
      }
      setCopiedKey(key);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setCopiedKey(null), resetMs);
      return true;
    },
    [resetMs],
  );

  const isCopied = useCallback((key = 'default') => copiedKey === key, [copiedKey]);

  return { copy, isCopied };
};
