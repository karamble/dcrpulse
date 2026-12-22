import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  fetchBisonrelayPage: vi.fn(),
  getBisonrelayContacts: vi.fn(),
  getBisonrelayIdentity: vi.fn(),
}));

vi.mock('./BisonrelayUserBar', () => ({
  BisonrelayUserBar: () => null,
}));

vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../../services/bisonrelayApi')>()),
  fetchBisonrelayPage: apiMocks.fetchBisonrelayPage,
  getBisonrelayContacts: apiMocks.getBisonrelayContacts,
  getBisonrelayIdentity: apiMocks.getBisonrelayIdentity,
}));

import {
  BisonrelayPages,
  decodeSegments,
  parseHash,
  readHash,
  resolvePageLink,
  rewritePageLinks,
} from './BisonrelayPages';

const UID = 'ab'.repeat(32);

afterEach(() => {
  cleanup();
  window.location.hash = '';
});

describe('decodeSegments', () => {
  it('decodes percent-encoded segments', () => {
    expect(decodeSegments(['a%20b', 'c'])).toEqual(['a b', 'c']);
  });

  it('rejects a malformed escape instead of throwing', () => {
    expect(decodeSegments(['ok', '%E0'])).toBeNull();
  });

  it('drops invisible direction and zero-width characters', () => {
    expect(decodeSegments(['a\u202eb', '%E2%80%AEx', 'z%E2%80%8Bw'])).toEqual(['ab', 'x', 'zw']);
  });
});

describe('readHash', () => {
  it('falls back to My Pages for a route that does not decode', () => {
    window.location.hash = `#pages/visit/${UID}/%E0`;
    expect(readHash()).toEqual({ kind: 'mine' });
    window.location.hash = '#pages/edit/%';
    expect(readHash()).toEqual({ kind: 'mine' });
  });

  it('still parses a valid visit route', () => {
    window.location.hash = `#pages/visit/${UID}/shop/item%201.md`;
    expect(readHash()).toEqual({ kind: 'visit', uid: UID, path: ['shop', 'item 1.md'] });
  });
});

describe('resolvePageLink', () => {
  it('ignores a link that does not decode', () => {
    expect(resolvePageLink(`br://${UID}/%E0`, UID)).toBeNull();
    expect(resolvePageLink('%', UID)).toBeNull();
  });

  it('resolves valid br:// and relative links', () => {
    expect(resolvePageLink(`br://${UID}/a%20b.md`, 'me')).toEqual({ uid: UID, path: ['a b.md'] });
    expect(resolvePageLink('/docs/x.md', UID)).toEqual({ uid: UID, path: ['docs', 'x.md'] });
  });
});

describe('rewritePageLinks', () => {
  const ME = 'cd'.repeat(32);
  const hrefs = (html: string) =>
    Array.from(new DOMParser().parseFromString(html, 'text/html').querySelectorAll('a')).map((a) => a.getAttribute('href'));

  it('points in-app links at the page route and leaves external links alone', () => {
    const out = rewritePageLinks(
      `<p><a href="docs/x.md">x</a> <a href="br://${UID}/a%20b.md">y</a> ` +
        '<a href="https://example.com" target="_blank">z</a> <a href="mailto:a@b.c">m</a> <a href="%">bad</a></p>',
      ME,
    );
    expect(hrefs(out)).toEqual([
      `#pages/visit/${ME}/docs/x.md`,
      `#pages/visit/${UID}/a%20b.md`,
      'https://example.com',
      'mailto:a@b.c',
      null,
    ]);
  });

  it('opens the same page the original link resolved to', () => {
    for (const href of ['docs/x.md', `br://${UID}/a%20b.md`, '/', 'api/wallet/send']) {
      const [out] = hrefs(rewritePageLinks(`<a href="${href}">l</a>`, ME));
      const want = resolvePageLink(href, ME)!;
      expect(out!.startsWith('#pages/visit/')).toBe(true);
      expect(parseHash(out!)).toEqual({ kind: 'visit', uid: want.uid, path: want.path });
    }
  });
});

describe('PageView form updates and history sync', () => {
  it('syncs PageForm hidden/input values across in-place form replacements and updates history[cursor]', async () => {
    apiMocks.fetchBisonrelayPage.mockReset();
    apiMocks.getBisonrelayContacts.mockResolvedValue([]);
    apiMocks.getBisonrelayIdentity.mockResolvedValue({ identity: 'ef'.repeat(32) });

    apiMocks.fetchBisonrelayPage
      .mockResolvedValueOnce({
        status: 200,
        session_id: 10,
        page_id: 1,
        segments: [
          {
            kind: 'form',
            fields: [
              { type: 'action', value: '/step' },
              { type: 'hidden', name: 'sku', value: 'SKU-OLD' },
              { type: 'intinput', name: 'qty', value: '2', label: 'Qty' },
              { type: 'submit', label: 'Continue' },
            ],
          },
        ],
      })
      .mockResolvedValueOnce({
        status: 200,
        session_id: 11,
        page_id: 2,
        segments: [
          {
            kind: 'form',
            fields: [
              { type: 'action', value: '/buy' },
              { type: 'hidden', name: 'sku', value: 'SKU-NEW' },
              { type: 'intinput', name: 'qty', value: '1', label: 'Qty' },
              { type: 'submit', label: 'Buy now' },
            ],
          },
        ],
      })
      .mockResolvedValueOnce({
        status: 200,
        session_id: 11,
        page_id: 3,
        segments: [],
      });

    window.location.hash = `#pages/visit/${UID}/shop.md`;
    render(<BisonrelayPages />);

    const continueBtn = await screen.findByRole('button', { name: 'Continue' });
    fireEvent.click(continueBtn);

    const buyBtn = await screen.findByRole('button', { name: 'Buy now' });
    fireEvent.click(buyBtn);
    await vi.waitFor(() => {
      expect(apiMocks.fetchBisonrelayPage).toHaveBeenCalledTimes(3);
    });

    expect(apiMocks.fetchBisonrelayPage.mock.calls[2][0]).toMatchObject({
      uid: UID,
      path: ['buy'],
      session_id: 11,
      parent_page: 2,
      data: { sku: 'SKU-NEW', qty: 1 },
    });
    expect(screen.getByText(/\/ buy$/)).toBeTruthy();
  });
});
