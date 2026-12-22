// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => {
  const addListener = vi.fn(() => () => {});
  const liveCtx = { addListener };
  return {
    addListener,
    liveCtx,
    getBisonrelayPosts: vi.fn(),
    getBisonrelayContacts: vi.fn(),
    getBisonrelayIdentity: vi.fn(),
    getBisonrelayPostBody: vi.fn(),
    getBisonrelayPostHearts: vi.fn(),
    getBisonrelayPostComments: vi.fn(),
    getBisonrelayPostReceiveReceipts: vi.fn(),
    getBisonrelayPostCommentReceipts: vi.fn(),
    getBisonrelayStatsPosts: vi.fn(),
    relayBisonrelayPost: vi.fn(),
  };
});

vi.mock('./BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => mocks.liveCtx,
}));

vi.mock('./BrSidebar', () => ({
  BrSidebar: () => null,
  navigateTo: (hash: string) => {
    window.location.hash = hash;
  },
}));

vi.mock('./brNotifPrefs', () => ({
  useBrNotifPrefs: () => [
    { pm: true, gc: true, feed: true, downloads: true },
    vi.fn(),
  ],
}));

vi.mock('../../services/bisonrelayApi', async () => {
  const actual = await vi.importActual<typeof import('../../services/bisonrelayApi')>(
    '../../services/bisonrelayApi',
  );
  return {
    ...actual,
    getBisonrelayPosts: mocks.getBisonrelayPosts,
    getBisonrelayContacts: mocks.getBisonrelayContacts,
    getBisonrelayIdentity: mocks.getBisonrelayIdentity,
    getBisonrelayPostBody: mocks.getBisonrelayPostBody,
    getBisonrelayPostHearts: mocks.getBisonrelayPostHearts,
    getBisonrelayPostComments: mocks.getBisonrelayPostComments,
    getBisonrelayPostReceiveReceipts: mocks.getBisonrelayPostReceiveReceipts,
    getBisonrelayPostCommentReceipts: mocks.getBisonrelayPostCommentReceipts,
    getBisonrelayStatsPosts: mocks.getBisonrelayStatsPosts,
    relayBisonrelayPost: mocks.relayBisonrelayPost,
  };
});

import { BisonrelayFeed } from './BisonrelayFeed';

const flush = async () => {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 0));
  });
};

describe('BisonrelayFeed cross-post detail navigation', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    const store = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => {
        store.set(k, String(v));
      },
      removeItem: (k: string) => {
        store.delete(k);
      },
      clear: () => store.clear(),
    });
    mocks.getBisonrelayPosts.mockResolvedValue([
      { author_id: 'aaaa1111aaaa1111', author_nick: 'Alice', id: 'postA', date: 1000, snippet: 'A' },
      { author_id: 'bbbb2222bbbb2222', author_nick: 'Bob', id: 'postB', date: 2000, snippet: 'B' },
    ]);
    mocks.getBisonrelayContacts.mockResolvedValue([]);
    mocks.getBisonrelayIdentity.mockResolvedValue({ identity: 'cccc3333cccc3333', nick: 'me' });
    mocks.getBisonrelayPostHearts.mockResolvedValue({ count: 0, hearted_by_me: false, hearts: [] });
    mocks.getBisonrelayPostComments.mockResolvedValue([]);
    mocks.getBisonrelayStatsPosts.mockResolvedValue({ subscribers_count: 3 });
  });

  afterEach(() => {
    window.location.hash = '';
    vi.unstubAllGlobals();
  });

  it('resets relay confirmation and ignores late body responses from the previous post', async () => {
    let resolveBodyA!: (v: any) => void;
    let resolveBodyB!: (v: any) => void;
    mocks.getBisonrelayPostBody.mockImplementation((uid: string, pid: string) => {
      if (uid === 'aaaa1111aaaa1111' && pid === 'postA') {
        return new Promise((r) => {
          resolveBodyA = r;
        });
      }
      return new Promise((r) => {
        resolveBodyB = r;
      });
    });

    window.location.hash = '#feed/post/aaaa1111aaaa1111/postA';
    const host = document.createElement('div');
    document.body.appendChild(host);
    const root = createRoot(host);

    try {
      await act(async () => {
        root.render(<BisonrelayFeed />);
      });
      await flush();

      const relayBtn = Array.from(host.querySelectorAll('button')).find(
        (b) => b.textContent?.trim() === 'Relay',
      );
      expect(relayBtn).toBeTruthy();
      await act(async () => {
        relayBtn!.click();
      });
      await flush();
      expect(host.textContent).toContain('Relay this post to your');

      // Navigate directly from Post A detail to Post B detail (as QuoteEmbedCard does).
      await act(async () => {
        window.location.hash = '#feed/post/bbbb2222bbbb2222/postB';
        window.dispatchEvent(new HashChangeEvent('hashchange'));
      });
      await flush();

      // Resolve Post B first, then late Post A second.
      await act(async () => {
        resolveBodyB({
          title: 'Post B',
          markdown: 'Trusted Body B',
          segments: [{ kind: 'text', html: '<p>Trusted Body B</p>' }],
        });
      });
      await flush();

      await act(async () => {
        resolveBodyA({
          title: 'Post A',
          markdown: 'Stale Body A',
          segments: [{ kind: 'text', html: '<p>Stale Body A</p>' }],
        });
      });
      await flush();

      expect(host.textContent).not.toContain('Relay this post to your');
      expect(host.textContent).toContain('Trusted Body B');
      expect(host.textContent).not.toContain('Stale Body A');
    } finally {
      await act(async () => {
        root.unmount();
      });
      host.remove();
    }
  });
});
