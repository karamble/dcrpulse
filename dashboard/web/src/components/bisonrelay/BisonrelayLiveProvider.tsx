// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { ReactNode, createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import {
  ARCHIVED_GROUP_ID,
  BisonrelayChatRef,
  BisonrelayContactGroups,
  BisonrelayLiveEvent,
  getBisonrelayContactGroups,
  getBisonrelayUnread,
  markBisonrelayRead,
} from '../../services/bisonrelayApi';
import { useWalletReady } from '../../hooks/useWalletReady';

type Listener = (evt: BisonrelayLiveEvent) => void;

interface BisonrelayLiveCtx {
  unread: Record<string, number>;
  totalUnread: number;
  clearUnread: (uid: string) => void;
  setActiveUid: (uid: string) => void;
  gcUnread: Record<string, number>;
  totalGCUnread: number;
  clearGCUnread: (gcid: string) => void;
  // Drop unread for any GC not in liveGcids - reconciles entries orphaned when a
  // GC we were kicked from / that was dissolved disappears from the list.
  pruneGCUnread: (liveGcids: string[]) => void;
  setActiveGCID: (gcid: string) => void;
  addListener: (fn: Listener) => () => void;
  contactGroups: BisonrelayContactGroups | null;
  refreshContactGroups: () => void;
}

const Ctx = createContext<BisonrelayLiveCtx | null>(null);

type Counts = Record<string, number>;

const withCount = (prev: Counts, id: string, n: number): Counts => {
  if ((prev[id] ?? 0) === n) return prev;
  const next = { ...prev };
  if (n > 0) next[id] = n;
  else delete next[id];
  return next;
};

const without = (prev: Counts, id: string): Counts => withCount(prev, id, 0);

const pageVisible = () => document.visibilityState === 'visible';

// A refreshed count settles shortly after a burst of messages; marking an open
// chat read waits a little longer so a burst costs one write.
const COUNT_DEBOUNCE_MS = 300;
const READ_DEBOUNCE_MS = 1000;
const RETRY_MIN_MS = 10000;
const RETRY_MAX_MS = 60000;

export const useBisonrelayLive = (): BisonrelayLiveCtx => {
  const c = useContext(Ctx);
  if (!c) throw new Error('useBisonrelayLive must be used inside BisonrelayLiveProvider');
  return c;
};

export const BisonrelayLiveProvider = ({ children }: { children: ReactNode }) => {
  // A watch-only wallet has no Bison Relay daemon; the live socket is skipped for it.
  const { isWatchOnly } = useWalletReady();
  // Unread messages per chat as Bison Relay keeps them, so they survive
  // reloads and closed tabs.
  const [pmCounts, setPMCounts] = useState<Counts>({});
  const [gcUnread, setGCUnread] = useState<Counts>({});
  // Daemon lines logged into a contact's thread badge only while the tab is
  // open, as they always have.
  const [lineCounts, setLineCounts] = useState<Counts>({});
  const [contactGroups, setContactGroups] = useState<BisonrelayContactGroups | null>(null);
  const listenersRef = useRef<Set<Listener>>(new Set());
  const activeUidRef = useRef<string>('');
  const activeGCIDRef = useRef<string>('');
  const timersRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  const refreshContactGroups = useCallback(() => {
    getBisonrelayContactGroups()
      .then(setContactGroups)
      .catch(() => {});
  }, []);

  const later = useCallback((key: string, ms: number, fn: () => void) => {
    const timers = timersRef.current;
    const t = timers.get(key);
    if (t) clearTimeout(t);
    timers.set(
      key,
      setTimeout(() => {
        timers.delete(key);
        fn();
      }, ms),
    );
  }, []);

  const cancel = useCallback((key: string) => {
    const t = timersRef.current.get(key);
    if (t) clearTimeout(t);
    timersRef.current.delete(key);
  }, []);

  // A chat is being read while it is open in a visible tab; its messages
  // never count, and a hidden tab reads nothing.
  const isRead = useCallback(
    (chat: BisonrelayChatRef) =>
      pageVisible() &&
      (chat.uid ? chat.uid === activeUidRef.current : chat.gcid === activeGCIDRef.current),
    [],
  );

  const dropChat = useCallback((chat: BisonrelayChatRef) => {
    if (chat.uid) {
      const uid = chat.uid;
      setPMCounts((prev) => without(prev, uid));
      setLineCounts((prev) => without(prev, uid));
    } else if (chat.gcid) {
      const gcid = chat.gcid;
      setGCUnread((prev) => without(prev, gcid));
    }
  }, []);

  const markRead = useCallback(
    (chat: BisonrelayChatRef, delay: number) => {
      const key = chat.uid ? `pm:${chat.uid}` : `gc:${chat.gcid}`;
      cancel(`count:${key}`);
      dropChat(chat);
      later(`read:${key}`, delay, () => {
        markBisonrelayRead(chat).catch(() => {});
      });
    },
    [cancel, dropChat, later],
  );

  const refreshCount = useCallback(
    (chat: BisonrelayChatRef) => {
      const key = chat.uid ? `pm:${chat.uid}` : `gc:${chat.gcid}`;
      later(`count:${key}`, COUNT_DEBOUNCE_MS, () => {
        getBisonrelayUnread(chat)
          .then((u) => {
            if (isRead(chat)) return;
            if (chat.uid) {
              const uid = chat.uid;
              setPMCounts((prev) => withCount(prev, uid, u.pm[uid] ?? 0));
            } else if (chat.gcid) {
              const gcid = chat.gcid;
              setGCUnread((prev) => withCount(prev, gcid, u.gc[gcid] ?? 0));
            }
          })
          .catch(() => {});
      });
    },
    [isRead, later],
  );

  // loadCounts replaces every count with Bison Relay's, retrying with backoff
  // while the daemon is not up yet.
  const retryRef = useRef(RETRY_MIN_MS);
  const loadCounts = useCallback(() => {
    cancel('load');
    getBisonrelayUnread()
      .then((u) => {
        retryRef.current = RETRY_MIN_MS;
        const pm = { ...u.pm };
        const gc = { ...u.gc };
        // The chat on screen is being read, whatever the snapshot says.
        if (pageVisible()) {
          delete pm[activeUidRef.current];
          delete gc[activeGCIDRef.current];
        }
        setPMCounts(pm);
        setGCUnread(gc);
      })
      .catch(() => {
        const wait = retryRef.current;
        retryRef.current = Math.min(wait * 2, RETRY_MAX_MS);
        later('load', wait, loadCounts);
      });
  }, [cancel, later]);

  useEffect(() => {
    refreshContactGroups();
  }, [refreshContactGroups]);

  const addListener = useCallback((fn: Listener) => {
    listenersRef.current.add(fn);
    return () => {
      listenersRef.current.delete(fn);
    };
  }, []);

  const clearUnread = useCallback(
    (uid: string) => {
      if (uid) dropChat({ uid });
    },
    [dropChat],
  );

  // Opening a chat in a visible tab marks it read in Bison Relay.
  const setActiveUid = useCallback(
    (uid: string) => {
      activeUidRef.current = uid;
      if (uid && pageVisible()) markRead({ uid }, 0);
    },
    [markRead],
  );

  const clearGCUnread = useCallback(
    (gcid: string) => {
      if (gcid) dropChat({ gcid });
    },
    [dropChat],
  );

  const pruneGCUnread = useCallback((liveGcids: string[]) => {
    const live = new Set(liveGcids);
    setGCUnread((prev) => {
      const keys = Object.keys(prev);
      if (keys.every((k) => live.has(k))) return prev;
      const next: Record<string, number> = {};
      for (const k of keys) if (live.has(k)) next[k] = prev[k];
      return next;
    });
  }, []);

  const setActiveGCID = useCallback(
    (gcid: string) => {
      activeGCIDRef.current = gcid;
      if (gcid && pageVisible()) markRead({ gcid }, 0);
    },
    [markRead],
  );

  // Coming back to the tab reads the open chat and catches up on counts
  // missed while the page slept.
  useEffect(() => {
    if (isWatchOnly) return undefined;
    const onVisible = () => {
      if (!pageVisible()) return;
      if (activeUidRef.current) markRead({ uid: activeUidRef.current }, 0);
      if (activeGCIDRef.current) markRead({ gcid: activeGCIDRef.current }, 0);
      loadCounts();
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => document.removeEventListener('visibilitychange', onVisible);
  }, [isWatchOnly, markRead, loadCounts]);

  useEffect(() => {
    const timers = timersRef.current;
    return () => {
      timers.forEach((t) => clearTimeout(t));
      timers.clear();
    };
  }, []);

  useEffect(() => {
    // A watch-only wallet has no Bison Relay daemon; skip the live socket (the
    // backend notifications loop also idles for watch-only).
    if (isWatchOnly) return;
    let ws: WebSocket | null = null;
    let cancelled = false;
    let retry = 1000;
    let retryTimer: ReturnType<typeof setTimeout> | null = null;

    const connect = () => {
      if (cancelled) return;
      const url = `${window.location.protocol === 'https:' ? 'wss' : 'ws'}://${window.location.host}/api/br/events`;
      ws = new WebSocket(url);
      ws.onopen = () => {
        retry = 1000;
        // Counts are read on every (re)connect: nothing is replayed for the
        // time the socket was down.
        loadCounts();
      };
      ws.onmessage = (e) => {
        try {
          const evt: BisonrelayLiveEvent = JSON.parse(e.data);
          listenersRef.current.forEach((fn) => {
            try { fn(evt); } catch { /* ignore */ }
          });
          if (evt.type === 'pm') {
            const uid = String((evt.payload as Record<string, unknown>)?.from ?? '');
            if (uid) {
              if (isRead({ uid })) markRead({ uid }, READ_DEBOUNCE_MS);
              else refreshCount({ uid });
            }
          }
          // Daemon system lines logged into a user's thread (blocked sales,
          // failed invoices, subscription errors, idle unsubscribes) badge
          // that conversation like a PM would.
          if (
            evt.type === 'file-invoice-capacity-low' ||
            evt.type === 'invoice-gen-failed' ||
            evt.type === 'posts-subscribe-error' ||
            evt.type === 'idle-unsubscribing'
          ) {
            const uid = String((evt.payload as Record<string, unknown>)?.uid ?? '');
            if (uid && !isRead({ uid })) {
              setLineCounts((prev) => ({ ...prev, [uid]: (prev[uid] ?? 0) + 1 }));
            }
          }
          if (evt.type === 'contact-groups-changed') {
            refreshContactGroups();
          }
          if (evt.type === 'gc-message') {
            const gcid = String((evt.payload as Record<string, unknown>)?.gcid ?? '');
            if (gcid) {
              if (isRead({ gcid })) markRead({ gcid }, READ_DEBOUNCE_MS);
              else refreshCount({ gcid });
            }
          }
          // Read in any tab or device: clear it here too.
          if (evt.type === 'chat-read') {
            const p = (evt.payload ?? {}) as Record<string, unknown>;
            if (p.uid) dropChat({ uid: String(p.uid) });
            if (p.gcid) dropChat({ gcid: String(p.gcid) });
          }
          // A GC we were removed from / that was dissolved leaves no sidebar row
          // to open and clear, so release its unread (and the nav dot) here.
          if (evt.type === 'gc-killed') {
            clearGCUnread(String((evt.payload as Record<string, unknown>)?.gcid ?? ''));
          } else if (evt.type === 'gc-parted' || evt.type === 'gc-members-removed') {
            const p = (evt.payload ?? {}) as Record<string, unknown>;
            if (p.self === true) clearGCUnread(String(p.gcid ?? ''));
          }
        } catch {
          /* ignore */
        }
      };
      ws.onclose = () => {
        if (cancelled) return;
        retryTimer = setTimeout(connect, retry);
        retry = Math.min(retry * 2, 30000);
      };
      ws.onerror = () => {
        try { ws?.close(); } catch { /* ignore */ }
      };
    };
    connect();

    return () => {
      cancelled = true;
      if (retryTimer) clearTimeout(retryTimer);
      try { ws?.close(); } catch { /* ignore */ }
    };
  }, [isWatchOnly, isRead, markRead, refreshCount, loadCounts, dropChat, clearGCUnread, refreshContactGroups]);

  // Archived contacts never badge; their counts are kept so a contact that
  // leaves the archive shows what it sent meanwhile.
  const unread = useMemo(() => {
    const archived = new Set<string>();
    Object.entries(contactGroups?.contacts ?? {}).forEach(([uid, a]) => {
      if (a.group === ARCHIVED_GROUP_ID) archived.add(uid);
    });
    const out: Counts = {};
    for (const [uid, n] of Object.entries(pmCounts)) if (!archived.has(uid)) out[uid] = n;
    for (const [uid, n] of Object.entries(lineCounts)) {
      if (!archived.has(uid)) out[uid] = (out[uid] ?? 0) + n;
    }
    return out;
  }, [pmCounts, lineCounts, contactGroups]);

  // The value identity must only change when live state changes: this provider
  // wraps the whole app, so an identity that churns per render re-renders
  // every consumer on every page.
  const value = useMemo<BisonrelayLiveCtx>(
    () => ({
      unread,
      totalUnread: Object.values(unread).reduce((a, b) => a + b, 0),
      clearUnread,
      setActiveUid,
      gcUnread,
      totalGCUnread: Object.values(gcUnread).reduce((a, b) => a + b, 0),
      clearGCUnread,
      pruneGCUnread,
      setActiveGCID,
      addListener,
      contactGroups,
      refreshContactGroups,
    }),
    [
      unread,
      gcUnread,
      contactGroups,
      clearUnread,
      setActiveUid,
      clearGCUnread,
      pruneGCUnread,
      setActiveGCID,
      addListener,
      refreshContactGroups,
    ],
  );

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
};
