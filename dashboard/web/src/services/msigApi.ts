// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import api from './api';
import { shorten } from '../utils/text';

export interface MsigPeer {
  uid: string;
  nick: string;
  pubkey?: string;
  xpub?: string;
  state: string;
  // Present once this peer's signature over the roster has been verified.
  // Only ever set after the check passed, so its presence is the fact.
  attestSig?: string;
  lastSeenTs?: number;
  reason?: string;
}

// MsigRosterPeer is one identity the initiator asserts. It is a claim about
// who holds a key, never a proof, and the UI has to say so.
export interface MsigRosterPeer {
  uid?: string;
  nick?: string;
  xpub?: string;
}

// MsigRosterAttest is one member's verified signature over the key set.
export interface MsigRosterAttest {
  xpub: string;
  sig: string;
}

// MsigRescanRequest is a wallet rescan the shared wallet still waits for.
export interface MsigRescanRequest {
  from: number;
  requestedAt: number;
}

export interface MsigProposalInput {
  txid: string;
  vout: number;
  tree: number;
  atoms: number;
}

export interface MsigProposalOutput {
  address: string;
  atoms: number;
  isChange: boolean;
}

export interface MsigQueueHop {
  uid: string;
  nick: string;
  state: string;
  sentAt?: number;
  deadline?: number;
  reason?: string;
}

export interface MsigProposal {
  txid: string;
  role: 'initiator' | 'cosigner';
  status: string;
  rawTx: string;
  sigCount: number;
  signedBy?: Record<string, boolean>;
  // inputs and outputs are absent on a payment known only from its sent notice.
  inputs?: MsigProposalInput[] | null;
  outputs?: MsigProposalOutput[] | null;
  // noticeOnly marks a payment this member was not asked to approve.
  noticeOnly?: boolean;
  feeAtoms: number;
  note?: string;
  reason?: string;
  queue?: MsigQueueHop[];
  hopTtlSecs?: number;
  fromUid?: string;
  fromNick?: string;
  createdAt: number;
  updatedAt: number;
  // The block height at which the payment request ends.
  expiryHeight?: number;
  // The network's last refusal to take the payment, while it is not sent.
  broadcastError?: string;
}

export interface MsigOwnHDKey {
  xpub: string;
  account: number;
}

export interface MsigCursor {
  next: number;
  importedThrough: number;
  lastUsed: number;
}

export interface MsigWallet {
  tempId: string;
  address?: string;
  label: string;
  m: number;
  n: number;
  network: string;
  transport?: 'manual' | '';
  hd?: boolean;
  xpubs?: string[];
  ownHd?: MsigOwnHDKey;
  ext?: MsigCursor;
  int?: MsigCursor;
  role: 'initiator' | 'cosigner';
  status: string;
  failReason?: string;
  createdHeight?: number;
  initiatorUid?: string;
  peers: MsigPeer[];
  createdAt: number;
  updatedAt: number;
  proposals?: Record<string, MsigProposal>;
  balanceAtoms?: number;
  keySetFingerprint?: string[];
  // This wallet's own verified signature over the key set.
  ownAttest?: string;
  attests?: MsigRosterAttest[];
  pendingRescan?: MsigRescanRequest;
  // Who the initiator says it invited: a claim, never a verified roster.
  proposedPeers?: MsigRosterPeer[];
  // When a setup still in progress fails by clock, in unix seconds.
  setupExpiresAt?: number;
  // An ended setup the user cleared from the list.
  hidden?: boolean;
  // When this member last downloaded the backup card, in unix seconds.
  backupExportedAt?: number;
}

export interface MsigUTXO {
  txid: string;
  vout: number;
  tree: number;
  atoms: number;
  confirmations: number;
  address?: string;
  locked?: boolean;
}

export interface MsigReceive {
  address: string;
  index: number;
  gapExhausted: boolean;
}

export interface MsigDetail {
  record: MsigWallet;
  walletName: string;
  isActiveWallet: boolean;
  utxos?: MsigUTXO[];
  balanceAtoms: number;
  receive?: MsigReceive;
  // The key set's 16 words, present once the key set is settled.
  keySetFingerprint?: string[];
  setupExpiresAt?: number;
  // The chain tip, sent while a payment is live, and the network's seconds per block.
  tipHeight?: number;
  blockSeconds?: number;
  // How many blocks past the tip a new payment request stays valid.
  requestExpiryBlocks?: number;
}

export interface MsigPendingItem {
  walletName: string;
  tempId: string;
  label: string;
  m: number;
  n: number;
  status: string;
  initiatorNick?: string;
  needsSwitch: boolean;
  kind: 'invite' | 'resume' | 'activate' | 'confirm';
  proposedPeers?: MsigRosterPeer[];
  transport?: 'manual' | '';
}

// A payment request waiting for this wallet's approval; answerBy is when the
// proposer's relay moves on, absent when unknown.
export interface MsigPendingRequest {
  tempId: string;
  label: string;
  txid: string;
  fromUid: string;
  fromNick: string;
  amountAtoms: number;
  createdAt: number;
  answerBy?: number;
}

export interface MsigPendingSummary {
  items: MsigPendingItem[];
  // count is items.length; approvals is requests.length.
  count: number;
  approvals: number;
  requests: MsigPendingRequest[];
}

export interface MsigInvitee {
  uid: string;
  nick: string;
}

export const listMsigWallets = async (): Promise<{ walletName: string; wallets: MsigWallet[] }> => {
  const { data } = await api.get('/msig/wallets');
  return { walletName: data.walletName, wallets: data.wallets ?? [] };
};

export const createMsigWallet = async (
  label: string,
  m: number,
  invitees: MsigInvitee[],
  transport: '' | 'manual',
  passphrase: string,
): Promise<MsigWallet> => {
  const { data } = await api.post<MsigWallet>('/msig/wallets/invite', { label, m, invitees, transport, passphrase });
  return data;
};

export interface MsigManualFrame {
  mid: string;
  toUid: string;
  toNick: string;
  type: string;
  body: string;
  ts: number;
}

export const getMsigOutbox = async (id: string): Promise<MsigManualFrame[]> => {
  const { data } = await api.get('/msig/outbox', { params: { id } });
  return data.frames ?? [];
};

export const markMsigDelivered = async (id: string, mid: string, toUid: string): Promise<void> => {
  await api.post('/msig/outbox/done', { id, mid, toUid });
};

export interface MsigImportResult {
  outcome: 'processed' | 'duplicate' | 'ignored';
  type: string;
  walletId?: string;
  label?: string;
}

export const importMsigFrame = async (req: {
  body: string;
  id?: string;
  fromUid?: string;
  fromLabel?: string;
}): Promise<MsigImportResult> => {
  const { data } = await api.post<MsigImportResult>('/msig/import', req);
  return data;
};

// msigFrameTypeLabel names a coordination message for humans.
export const msigFrameTypeLabel = (type: string): string => {
  switch (type) {
    case 'invite':
      return 'Invitation';
    case 'accept':
      return 'Acceptance';
    case 'decline':
      return 'Decline';
    case 'roster':
      return 'Key set';
    case 'ready':
      return 'Key set confirmation';
    case 'attest_set':
      return "Everyone's confirmations";
    case 'invite_cancel':
      return 'Cancellation';
    case 'sign_req':
      return 'Payment request';
    case 'sig':
      return 'Signature';
    case 'sig_decline':
      return 'Payment refusal';
    case 'broadcast':
      return 'Payment sent notice';
    case 'abort':
      return 'Payment withdrawal';
    default:
      return type;
  }
};

export const acceptMsigInvite = async (id: string, passphrase: string): Promise<void> => {
  await api.post('/msig/wallets/accept', { id, passphrase });
};

// The initiator signs off on the assembled key set. Nothing is announced and
// no address exists until this runs.
export const activateMsigRound = async (id: string, passphrase: string): Promise<void> => {
  await api.post('/msig/wallets/activate', { id, passphrase });
};

// A cosigner signs off on the roster it received. The receive address only
// appears once every cosigner has done this.
export const confirmMsigRoster = async (id: string, passphrase: string): Promise<void> => {
  await api.post('/msig/wallets/confirm', { id, passphrase });
};

export const freshMsigAddress = async (id: string): Promise<MsigReceive> => {
  const { data } = await api.post<MsigReceive>('/msig/receive', { id });
  return { ...data, gapExhausted: false };
};

// hideMsigWallet clears an ended setup from the list, or brings it back.
export const hideMsigWallet = async (id: string, hidden: boolean): Promise<void> => {
  await api.post('/msig/hide', { id, hidden });
};

export const declineMsigInvite = async (id: string, reason?: string): Promise<void> => {
  await api.post('/msig/wallets/decline', { id, reason });
};

export const cancelMsigRound = async (id: string): Promise<void> => {
  await api.post('/msig/wallets/cancel', { id });
};

export const getMsigDetail = async (id: string): Promise<MsigDetail> => {
  const { data } = await api.get<MsigDetail>('/msig/wallets/detail', { params: { id } });
  return data;
};

export interface MsigHistoryMember {
  uid?: string;
  nick?: string;
  you?: boolean;
}

// MsigHistoryEntry is one transaction into or out of a shared wallet, read
// from the active wallet's own records.
export interface MsigHistoryEntry {
  txid: string;
  kind: 'received' | 'sent';
  // height is -1 while the transaction is unmined.
  height: number;
  confirmations: number;
  timestamp: number;
  amountAtoms: number;
  feeAtoms?: number;
  outputs: MsigProposalOutput[] | null;
  proposer?: MsigHistoryMember;
  signers?: MsigHistoryMember[];
  part?: 'proposed' | 'approved' | 'signed' | 'not_asked' | 'not_signed';
  note?: string;
}

export interface MsigHistory {
  entries: MsigHistoryEntry[];
  tipHeight: number;
}

export const getMsigHistory = async (id: string): Promise<MsigHistory> => {
  const { data } = await api.get<MsigHistory>('/msig/wallets/history', { params: { id } });
  return data;
};

export const getMsigBackup = async (id: string): Promise<unknown> => {
  const { data } = await api.get('/msig/wallets/backup', { params: { id } });
  return data;
};

export const getMsigPending = async (): Promise<MsigPendingItem[]> => {
  const { data } = await api.get('/msig/pending');
  return data.items ?? [];
};

// getMsigPendingSummary reads what waits on this user: setup steps across
// every wallet plus the payment requests waiting in the active one.
export const getMsigPendingSummary = async (): Promise<MsigPendingSummary> => {
  const { data } = await api.get('/msig/pending');
  return {
    items: data.items ?? [],
    count: data.count ?? 0,
    approvals: data.approvals ?? 0,
    requests: data.requests ?? [],
  };
};

export const refreshMsig = async (): Promise<void> => {
  await api.post('/msig/refresh');
};

export const restoreMsigWallet = async (card: unknown, passphrase?: string): Promise<MsigWallet> => {
  const { data } = await api.post<MsigWallet>('/msig/wallets/restore', { card, passphrase });
  return data;
};

export interface MsigRecipient {
  address: string;
  amountAtoms: number;
}

export const proposeMsigSpend = async (
  walletId: string,
  recipients: MsigRecipient[],
  sendAll: boolean,
  queueUids: string[],
  note: string,
  hopTtlSecs: number,
  passphrase: string,
  expected?: { expectedTotalAtoms: number; expectedFeeAtoms: number },
): Promise<MsigProposal> => {
  const { data } = await api.post<MsigProposal>('/msig/proposals/propose', {
    walletId, recipients, sendAll, queueUids, note, hopTtlSecs, passphrase, ...expected,
  });
  return data;
};

export interface MsigSpendPreview {
  inputs: MsigProposalInput[];
  outputs: MsigProposalOutput[];
  feeAtoms: number;
  // What leaves the shared funds: the recipients plus the fee.
  totalAtoms: number;
}

// previewMsigSpend builds a payment without signing or storing it.
export const previewMsigSpend = async (
  walletId: string,
  recipients: MsigRecipient[],
  sendAll: boolean,
): Promise<MsigSpendPreview> => {
  const { data } = await api.post<MsigSpendPreview>('/msig/proposals/preview', { walletId, recipients, sendAll });
  return data;
};

export const signMsigProposal = async (
  walletId: string,
  txid: string,
  passphrase: string,
): Promise<void> => {
  await api.post('/msig/proposals/sign', { walletId, txid, passphrase });
};

export const rejectMsigProposal = async (walletId: string, txid: string, reason?: string): Promise<void> => {
  await api.post('/msig/proposals/reject', { walletId, txid, reason });
};

export const abortMsigProposal = async (walletId: string, txid: string): Promise<void> => {
  await api.post('/msig/proposals/abort', { walletId, txid });
};

export const rebroadcastMsigProposal = async (walletId: string, txid: string): Promise<void> => {
  await api.post('/msig/proposals/rebroadcast', { walletId, txid });
};

export const msigProposalLabel = (status: string): string => {
  switch (status) {
    case 'collecting':
      return 'Waiting for approvals';
    case 'ready':
      return 'Signed, not sent yet';
    case 'invalid':
      return 'A signature did not check out';
    case 'broadcast':
      return 'Sent';
    case 'confirmed':
      return 'Confirmed';
    case 'incoming':
      return 'Needs your approval';
    case 'signed':
      return 'You approved';
    case 'declined':
      return 'You declined';
    case 'failed':
      return 'Failed';
    case 'aborted':
      return 'Cancelled';
    case 'superseded':
      return 'Replaced';
    case 'expired':
      return 'Expired';
    default:
      return status;
  }
};

// msigProposalNote explains in one line what a payment status means for the user.
export const msigProposalNote = (status: string): string | null => {
  switch (status) {
    case 'ready':
      return 'All signatures are in, but sending did not go through. Try again.';
    case 'invalid':
      return 'Cancel it and create the payment again.';
    case 'broadcast':
      return 'Waiting for the first confirmation.';
    case 'superseded':
      return 'These funds were spent by a different payment, so this one can never go through.';
    case 'expired':
      return 'It can no longer go through. Create it again if it is still needed.';
    default:
      return null;
  }
};

// msigPaymentReason turns why a payment stopped into a sentence, or null when
// the status line already says it.
export const msigPaymentReason = (p: { status: string; role: string; reason?: string }): string | null => {
  const reason = p.reason ?? '';
  if (!reason) return null;
  if (reason === 'cancelled locally') return 'You cancelled this payment.';
  if (reason === 'no cosigner left to ask') return 'No cosigner left to ask. Create it again and pick other cosigners.';
  if (reason === 'the payment request expired unmined') return null;
  if (reason === 'another payment spent these funds first') return null;
  if (reason.startsWith('withdrawn by ')) return `${reason.slice('withdrawn by '.length)} withdrew this payment request.`;
  if (reason.startsWith('invalid signatures: ')) return `The signatures did not check out: ${reason.slice('invalid signatures: '.length)}`;
  if (p.status === 'declined' && p.role === 'cosigner') return `Your reason: ${reason}`;
  return reason;
};

export const msigHopLabel = (state: string): string => {
  switch (state) {
    case 'pending':
      return 'Waiting in queue';
    case 'sent':
      return 'Asked to approve';
    case 'signed':
      return 'Approved';
    case 'declined':
      return 'Declined';
    case 'timeout':
      return 'Did not answer in time';
    default:
      return state;
  }
};

// Status labels shared by the list, banner and detail screens. needsSwitch
// marks a record whose wallet is not the active one.
export const msigStatusLabel = (status: string, { needsSwitch = false } = {}): string => {
  switch (status) {
    case 'inviting':
      return 'Waiting for cosigners to join';
    case 'reviewing':
      return 'Review and sign';
    case 'activating':
      return 'Waiting for cosigners to confirm';
    case 'active':
      return 'Active';
    case 'invited':
      return 'Invitation received';
    case 'accepted':
      return 'Waiting for the key set';
    case 'confirming':
      return 'Compare and confirm';
    case 'attested':
      return 'Waiting for the other cosigners';
    case 'pending_import':
      return needsSwitch ? 'Switch wallet to finish' : 'Finishing setup';
    case 'declined':
      return 'Declined';
    case 'failed':
      return 'Ended';
    default:
      return status;
  }
};

// msigMemberState says how far a member is: it declined, signed the key set,
// gave its key, or has only been invited.
export const msigMemberState = (member: { state?: string; xpub?: string; attestSig?: string }): string => {
  if (member.state === 'declined') return 'Declined';
  if (member.attestSig) return 'Confirmed';
  if (member.xpub) return 'Joined';
  return 'Invited';
};

// msigWaitingFor lists the messages this member expects back and from whom,
// read from the setup status, each cosigner's progress and payment requests.
export const msigWaitingFor = (wallet: MsigWallet): { uid: string; name: string; what: string }[] => {
  const out: { uid: string; name: string; what: string }[] = [];
  const peers = wallet.peers ?? [];
  if (wallet.role === 'initiator') {
    if (wallet.status === 'inviting') {
      for (const p of peers.filter((q) => !q.xpub && q.state !== 'declined')) {
        out.push({ uid: p.uid, name: msigMemberName(p), what: 'their acceptance' });
      }
    }
    if (wallet.status === 'activating') {
      for (const p of peers.filter((q) => !q.attestSig)) {
        out.push({ uid: p.uid, name: msigMemberName(p), what: 'their key set confirmation' });
      }
    }
  } else {
    const initiator = peers.find((p) => p.uid === wallet.initiatorUid) ?? peers[0];
    if (initiator && wallet.status === 'accepted') {
      out.push({ uid: initiator.uid, name: msigMemberName(initiator), what: 'the key set' });
    }
    if (initiator && wallet.status === 'attested') {
      out.push({ uid: initiator.uid, name: msigMemberName(initiator), what: "everyone's confirmations" });
    }
  }
  for (const p of Object.values(wallet.proposals ?? {})) {
    if (p.role !== 'initiator' || p.status !== 'collecting') continue;
    for (const h of (p.queue ?? []).filter((q) => q.state === 'sent')) {
      out.push({ uid: h.uid, name: msigMemberName(h), what: 'their answer to a payment request' });
    }
  }
  return out;
};

// msigTone picks the badge tone for a shared wallet or payment status.
export const msigTone = (status: string): 'success' | 'warning' | 'destructive' | 'muted' => {
  switch (status) {
    case 'active':
    case 'confirmed':
    case 'broadcast':
      return 'success';
    case 'pending_import':
    case 'incoming':
    case 'invalid':
    case 'ready':
      return 'warning';
    case 'failed':
    case 'declined':
    case 'aborted':
    case 'superseded':
      return 'destructive';
    default:
      return 'muted';
  }
};

// msigMemberName names a member by nickname, else by the start of its id.
export const msigMemberName = (member: { uid?: string; nick?: string }): string =>
  member.nick || shorten(member.uid ?? '', 12, 0);

// msigFailReason turns why a setup ended into a sentence for its members.
export const msigFailReason = (reason: string): string => {
  switch (reason) {
    case 'cancelled locally':
      return 'You cancelled this setup.';
    case 'declined locally':
      return 'You declined this invitation.';
    case 'invite round expired':
      return 'This setup expired before everyone joined.';
    default:
      // Backend reasons predate the key set wording; they read in it here.
      return `Setup stopped: ${reason.replace(/\broster\b/g, 'key set').replace(/\bround\b/g, 'setup')}`;
  }
};
