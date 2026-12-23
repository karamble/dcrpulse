// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { getChainMode, type ChainModeStatus } from '../services/api';

let cache: { at: number; data: ChainModeStatus } | null = null;
const CACHE_MS = 10_000;

// loadChainMode shares one request between the pages that gate on the mode.
const loadChainMode = async (): Promise<ChainModeStatus> => {
  if (cache && Date.now() - cache.at < CACHE_MS) return cache.data;
  const data = await getChainMode();
  cache = { at: Date.now(), data };
  return data;
};

// resetChainModeCache drops the cached mode, after a switch and in tests.
export const resetChainModeCache = () => {
  cache = null;
};

// useChainMode reports whether the box runs a full node or SPV; loading stays
// true until the mode is known.
export const useChainMode = () => {
  const [status, setStatus] = useState<ChainModeStatus | null>(cache?.data ?? null);
  const [settled, setSettled] = useState<boolean>(cache !== null);
  useEffect(() => {
    let alive = true;
    loadChainMode()
      .then((s) => {
        if (!alive) return;
        setStatus(s);
        setSettled(true);
      })
      .catch(() => {
        if (alive) setSettled(true);
      });
    return () => {
      alive = false;
    };
  }, []);
  return { mode: status?.mode ?? 'full', handover: !!status?.handover, loading: status === null && !settled };
};
