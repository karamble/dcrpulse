import { describe, expect, it, vi } from 'vitest';

vi.mock('./api', () => ({
  default: { get: vi.fn(async () => ({ data: { items: null, count: 2, approvals: 3, requests: null } })) },
}));

import {
  getMsigPendingSummary,
  type MsigWallet,
  msigFailReason,
  msigFrameTypeLabel,
  msigHopLabel,
  msigMemberName,
  msigPaymentReason,
  msigProposalLabel,
  msigProposalNote,
  msigMemberState,
  msigStatusLabel,
  msigTone,
  msigWaitingFor,
} from './msigApi';

const uid = 'ab'.repeat(32);

describe('msigMemberName', () => {
  it('prefers the nickname', () => {
    expect(msigMemberName({ uid, nick: 'alice' })).toBe('alice');
  });

  it('falls back to the start of the id, marked as cut', () => {
    expect(msigMemberName({ uid })).toBe(`${uid.slice(0, 12)}…`);
    expect(msigMemberName({ uid, nick: '' })).toBe(`${uid.slice(0, 12)}…`);
  });

  it('leaves a short id whole and copes with none', () => {
    expect(msigMemberName({ uid: 'abc' })).toBe('abc');
    expect(msigMemberName({})).toBe('');
  });
});

describe('msigFailReason', () => {
  it('says plainly what this member did', () => {
    expect(msigFailReason('cancelled locally')).toBe('You cancelled this setup.');
    expect(msigFailReason('declined locally')).toBe('You declined this invitation.');
    expect(msigFailReason('invite round expired')).toBe('This setup expired before everyone joined.');
  });

  it('passes any other reason through after a lead-in', () => {
    expect(msigFailReason('declined by bob')).toBe('Setup stopped: declined by bob');
  });
});

describe('msigTone', () => {
  it.each([
    ['active', 'success'],
    ['confirmed', 'success'],
    ['broadcast', 'success'],
    ['pending_import', 'warning'],
    ['incoming', 'warning'],
    ['invalid', 'warning'],
    ['ready', 'warning'],
    ['failed', 'destructive'],
    ['declined', 'destructive'],
    ['aborted', 'destructive'],
    ['superseded', 'destructive'],
    ['collecting', 'muted'],
    ['inviting', 'muted'],
  ] as const)('tones %s as %s', (status, tone) => {
    expect(msigTone(status)).toBe(tone);
  });
});

describe('msigFrameTypeLabel', () => {
  it.each([
    ['invite', 'Invitation'],
    ['accept', 'Acceptance'],
    ['decline', 'Decline'],
    ['roster', 'Key set'],
    ['ready', 'Key set confirmation'],
    ['attest_set', "Everyone's confirmations"],
    ['invite_cancel', 'Cancellation'],
    ['sign_req', 'Payment request'],
    ['sig', 'Signature'],
    ['sig_decline', 'Payment refusal'],
    ['broadcast', 'Payment sent notice'],
    ['abort', 'Payment withdrawal'],
  ])('names %s as %s', (type, label) => {
    expect(msigFrameTypeLabel(type)).toBe(label);
  });
});

describe('msigStatusLabel', () => {
  it('reads a setup being finished by whether a switch is needed', () => {
    expect(msigStatusLabel('pending_import')).toBe('Finishing setup');
    expect(msigStatusLabel('pending_import', { needsSwitch: true })).toBe('Switch wallet to finish');
  });

  it('calls a setup that ended plainly', () => {
    expect(msigStatusLabel('failed')).toBe('Ended');
    expect(msigStatusLabel('accepted')).toBe('Waiting for the key set');
  });
});

describe('msigMemberState', () => {
  it('reads how far a member is', () => {
    expect(msigMemberState({ state: 'declined', xpub: 'x' })).toBe('Declined');
    expect(msigMemberState({ xpub: 'x', attestSig: 's' })).toBe('Confirmed');
    expect(msigMemberState({ xpub: 'x' })).toBe('Joined');
    expect(msigMemberState({ state: 'invited' })).toBe('Invited');
  });
});

describe('msigWaitingFor', () => {
  const now = Math.floor(Date.now() / 1000);
  const base = (over: Partial<MsigWallet>): MsigWallet => ({
    tempId: 'round', label: 'shared', m: 2, n: 3, network: 'mainnet', role: 'initiator',
    status: 'inviting', peers: [], createdAt: now, updatedAt: now, ...over,
  });
  const bob = { uid: 'bb'.repeat(32), nick: 'bob', state: 'invited' };
  const carol = { uid: 'cc'.repeat(32), nick: 'carol', state: 'accepted', xpub: 'dpubCarol' };

  it('waits on the cosigners who have not accepted', () => {
    expect(msigWaitingFor(base({ peers: [bob, carol] })).map((w) => `${w.name}: ${w.what}`)).toEqual([
      'bob: their acceptance',
    ]);
  });

  it('waits on the initiator for the key set and then the confirmations', () => {
    const alice = { uid: 'aa'.repeat(32), nick: 'alice', state: 'accepted' };
    const cosigner = { role: 'cosigner' as const, initiatorUid: alice.uid, peers: [alice] };
    expect(msigWaitingFor(base({ ...cosigner, status: 'accepted' }))[0]).toMatchObject({ name: 'alice', what: 'the key set' });
    expect(msigWaitingFor(base({ ...cosigner, status: 'attested' }))[0]).toMatchObject({
      name: 'alice',
      what: "everyone's confirmations",
    });
    expect(msigWaitingFor(base({ ...cosigner, status: 'confirming' }))).toEqual([]);
  });

  it('waits on the cosigner holding a payment request', () => {
    const w = base({
      status: 'active',
      peers: [carol],
      proposals: {
        tx: {
          txid: 'ab'.repeat(32), role: 'initiator', status: 'collecting', rawTx: '', sigCount: 1,
          inputs: [], outputs: [], feeAtoms: 0, createdAt: now, updatedAt: now,
          queue: [{ uid: carol.uid, nick: 'carol', state: 'sent' }, { uid: bob.uid, nick: 'bob', state: 'pending' }],
        },
      },
    });
    expect(msigWaitingFor(w).map((x) => `${x.name}: ${x.what}`)).toEqual(['carol: their answer to a payment request']);
  });
});

describe('payment status copy', () => {
  it.each([
    ['collecting', 'Waiting for approvals'],
    ['ready', 'Signed, not sent yet'],
    ['invalid', 'A signature did not check out'],
    ['broadcast', 'Sent'],
    ['superseded', 'Replaced'],
    ['declined', 'You declined'],
  ])('labels %s as %s', (status, label) => {
    expect(msigProposalLabel(status)).toBe(label);
  });

  it('explains the statuses that need it', () => {
    expect(msigProposalNote('ready')).toBe('All signatures are in, but sending did not go through. Try again.');
    expect(msigProposalNote('broadcast')).toBe('Waiting for the first confirmation.');
    expect(msigProposalNote('collecting')).toBeNull();
  });

  it('reads a cosigner who let the time run out plainly', () => {
    expect(msigHopLabel('timeout')).toBe('Did not answer in time');
  });
});

describe('msigPaymentReason', () => {
  const r = (reason: string, status = 'failed', role = 'initiator') => msigPaymentReason({ reason, status, role });

  it('says what this member did', () => {
    expect(r('cancelled locally', 'aborted')).toBe('You cancelled this payment.');
    expect(r('no cosigner left to ask')).toBe('No cosigner left to ask. Create it again and pick other cosigners.');
  });

  it('names who withdrew a request', () => {
    expect(r('withdrawn by alice', 'aborted', 'cosigner')).toBe('alice withdrew this payment request.');
  });

  it('leaves out what the status line already says', () => {
    expect(r('the payment request expired unmined', 'expired')).toBeNull();
    expect(r('another payment spent these funds first', 'superseded')).toBeNull();
    expect(msigPaymentReason({ status: 'collecting', role: 'initiator' })).toBeNull();
  });

  it('keeps the detail of a bad signature and a declining cosigner own words', () => {
    expect(r('invalid signatures: input 0 carries a malformed signature', 'invalid')).toBe(
      'The signatures did not check out: input 0 carries a malformed signature',
    );
    expect(r('wrong amount', 'declined', 'cosigner')).toBe('Your reason: wrong amount');
  });
});

describe('getMsigPendingSummary', () => {
  it('fills absent lists with empty ones and keeps both counts', async () => {
    expect(await getMsigPendingSummary()).toEqual({ items: [], count: 2, approvals: 3, requests: [] });
  });
});
