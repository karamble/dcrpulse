// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef } from 'react';
import { useBisonrelayLive } from '../../bisonrelay/BisonrelayLiveProvider';
import { useVisiblePoll } from '../../../hooks/useVisiblePoll';

// A burst of coordination frames reloads once, this long after the last one.
export const MSIG_EVENT_DEBOUNCE_MS = 300;

// useMsigEvents runs load at once, again after every shared-wallet frame or
// engine commit, and every pollMs while the page is visible when given.
export const useMsigEvents = (load: () => void, { pollMs }: { pollMs?: number } = {}) => {
  const { addListener } = useBisonrelayLive();
  const loadRef = useRef(load);
  loadRef.current = load;

  useEffect(() => {
    load();
  }, [load]);

  // msig-state marks the engine's commit, which the raw arrival event races.
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | null = null;
    const remove = addListener((evt) => {
      if (evt.type !== 'msig' && evt.type !== 'msig-state') return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => loadRef.current(), MSIG_EVENT_DEBOUNCE_MS);
    });
    return () => {
      if (timer) clearTimeout(timer);
      remove();
    };
  }, [addListener]);

  useVisiblePoll(() => loadRef.current(), pollMs ?? 0, { enabled: (pollMs ?? 0) > 0, immediate: false });
};
