import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import type {
  MsigDetail,
  MsigManualFrame,
  MsigPendingItem,
  MsigProposal,
  MsigWallet,
} from '../../../services/msigApi';

// The words the shared-wallet screens moved away from: setup, key set and sent read plainer.
const OLD_WORDS = /\b(round|roster|broadcast)\b/i;

let wallets: MsigWallet[] = [];
let pending: MsigPendingItem[] = [];
let detail: MsigDetail;
let frames: MsigManualFrame[] = [];

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    listMsigWallets: vi.fn(async () => ({ walletName: 'main', wallets })),
    getMsigPending: vi.fn(async () => pending),
    getMsigDetail: vi.fn(async () => detail),
    getMsigOutbox: vi.fn(async () => frames),
  };
});

vi.mock('../../../services/bisonrelayApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/bisonrelayApi')>();
  return {
    ...mod,
    getBisonrelayStatus: vi.fn(async () => ({ stage: 'ready', lastUpdated: new Date().toISOString() })),
    getBisonrelayIdentity: vi.fn(async () => ({ identity: 'ff'.repeat(32) })),
  };
});

import { SharedWalletsPage } from './SharedWalletsPage';
import { SharedWalletDetailPage } from './SharedWalletDetailPage';
import { DialogProvider } from '../../common/DialogProvider';

afterEach(() => {
  cleanup();
  wallets = [];
  pending = [];
  frames = [];
});

const now = Math.floor(Date.now() / 1000);
const alice = 'aa'.repeat(32);
const bob = 'bb'.repeat(32);

const record = (status: string, over: Partial<MsigWallet> = {}): MsigWallet => ({
  tempId: `round-${status}`, label: `wallet ${status}`, m: 2, n: 3, network: 'mainnet', role: 'initiator',
  status, address: 'DcSharedWalletIdentityAddress', createdAt: now, updatedAt: now, initiatorUid: alice,
  peers: [
    { uid: alice, nick: 'alice', state: 'roster_sent', xpub: 'dpubAlice' },
    { uid: bob, nick: 'bob', state: 'invited' },
  ],
  ...over,
});

let seq = 0;
const proposal = (status: string, role: 'initiator' | 'cosigner'): MsigProposal => ({
  txid: (seq++).toString(16).padStart(2, '0').repeat(32), role, status, rawTx: '', sigCount: 1,
  inputs: [{ txid: 'cd'.repeat(32), vout: 0, tree: 0, atoms: 300_000_000 }],
  outputs: [{ address: 'DsRecipientOfThePayment', atoms: 100_000_000, isChange: false }],
  feeAtoms: 10_000, fromNick: 'alice', createdAt: now, updatedAt: now,
  queue: ['pending', 'sent', 'signed', 'declined', 'timeout'].map((state, i) => ({
    uid: `${i}`.repeat(64), nick: `hop ${state}`, state, sentAt: now - 60, deadline: now + 3600,
  })),
});

const renderAt = (path: string) =>
  render(
    <DialogProvider>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/wallet/shared" element={<SharedWalletsPage />} />
          <Route path="/wallet/shared/:id" element={<SharedWalletDetailPage />} />
        </Routes>
      </MemoryRouter>
    </DialogProvider>,
  );

// Each text node is checked on its own: joined textContent runs words together.
const expectPlainWords = () => {
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const found: string[] = [];
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (OLD_WORDS.test(node.nodeValue ?? '')) found.push(node.nodeValue ?? '');
  }
  expect(found).toEqual([]);
};

describe('shared wallet wording', () => {
  it('the list, its banners and the help use the plain words', async () => {
    const statuses = ['inviting', 'reviewing', 'activating', 'active', 'invited', 'accepted', 'confirming', 'attested', 'pending_import', 'declined'];
    wallets = [
      ...statuses.map((s) => record(s)),
      record('failed', { failReason: 'the initiator sent a second, different key set for this round' }),
      record('failed', { tempId: 'other', failReason: 'roster contradicts the invite' }),
    ];
    pending = (['invite', 'activate', 'confirm', 'resume'] as const).flatMap((kind) =>
      [false, true].map((needsSwitch) => ({
        walletName: 'main', tempId: `${kind}-${needsSwitch}`, label: `pending ${kind}`, m: 2, n: 3,
        status: 'invited', initiatorNick: 'alice', needsSwitch, kind,
        proposedPeers: [{ uid: bob, nick: 'bob' }],
      })),
    );
    renderAt('/wallet/shared');
    expect((await screen.findAllByText('pending invite', { exact: false })).length).toBe(2);
    expect(await screen.findByText('wallet active')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'About shared wallets' }));
    expectPlainWords();
  });

  it('an active wallet with payments in every state uses the plain words', async () => {
    const statuses = ['incoming', 'collecting', 'ready', 'invalid', 'broadcast', 'confirmed', 'signed', 'declined', 'failed', 'aborted', 'superseded', 'expired'];
    const proposals: Record<string, MsigProposal> = {};
    for (const s of statuses) {
      for (const role of ['initiator', 'cosigner'] as const) {
        const p = proposal(s, role);
        proposals[p.txid] = p;
      }
    }
    detail = {
      record: record('active', { transport: 'manual', proposals }), walletName: 'main', isActiveWallet: true,
      balanceAtoms: 0, tipHeight: 1000, blockSeconds: 300, requestExpiryBlocks: 288,
    };
    frames = ['invite', 'accept', 'decline', 'roster', 'ready', 'attest_set', 'invite_cancel', 'sign_req', 'sig', 'sig_decline', 'broadcast', 'abort'].map(
      (type, i) => ({ mid: `${i}`, toUid: bob, toNick: 'bob', type, body: '--msig[v=1]--e30=', ts: now }),
    );
    renderAt('/wallet/shared/round-active');
    expect(await screen.findByText('wallet active')).toBeTruthy();
    expect(await screen.findByText('Payment withdrawal')).toBeTruthy();
    expectPlainWords();
  });

  it.each(['reviewing', 'confirming', 'activating', 'attested', 'invited'])(
    'a wallet in setup (%s) uses the plain words',
    async (status) => {
      detail = {
        record: record(status, { role: status === 'reviewing' || status === 'activating' ? 'initiator' : 'cosigner' }),
        walletName: 'main', isActiveWallet: true, balanceAtoms: 0,
        keySetFingerprint: Array.from({ length: 16 }, (_, i) => `word${i}`),
        setupExpiresAt: now + 86400,
      };
      renderAt(`/wallet/shared/round-${status}`);
      expect(await screen.findByText(`wallet ${status}`)).toBeTruthy();
      expectPlainWords();
    },
  );
});
