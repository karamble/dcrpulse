import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { SetupProgress } from './SetupProgress';
import type { MsigPeer, MsigWallet } from '../../../services/msigApi';

afterEach(cleanup);

const now = Math.floor(Date.now() / 1000);
const alice = 'aa'.repeat(32);
const bob = 'bb'.repeat(32);
const carol = 'cc'.repeat(32);

const peer = (uid: string, nick: string, over: Partial<MsigPeer> = {}): MsigPeer => ({
  uid, nick, state: 'invited', ...over,
});

const wallet = (role: 'initiator' | 'cosigner', status: string, peers: MsigPeer[]): MsigWallet => ({
  tempId: 'round', label: 'shared', m: 2, n: peers.length + 1, network: 'mainnet', role, status,
  initiatorUid: role === 'cosigner' ? alice : undefined, peers, createdAt: now, updatedAt: now,
});

const current = () => screen.getByRole('listitem', { current: 'step' });

describe('SetupProgress for the initiator', () => {
  it('names the cosigners who have not joined yet', () => {
    render(
      <SetupProgress
        rec={wallet('initiator', 'inviting', [peer(bob, 'bob', { xpub: 'dpubBob' }), peer(carol, 'carol')])}
        canAct
      />,
    );
    expect(current().textContent).toContain('Cosigners join');
    expect(current().textContent).toContain('1 of 2 joined. Waiting for carol.');
    expect(screen.getByText('Invitations sent').textContent).toContain('(done)');
  });

  it('asks the initiator to check the keys once everyone joined', () => {
    render(<SetupProgress rec={wallet('initiator', 'reviewing', [peer(bob, 'bob', { xpub: 'dpubBob' })])} canAct />);
    expect(current().textContent).toContain('You check the keys and sign');
  });

  it('names the cosigners who have not confirmed yet', () => {
    render(
      <SetupProgress
        rec={wallet('initiator', 'activating', [
          peer(bob, 'bob', { xpub: 'dpubBob', attestSig: 'sigBob', state: 'ready' }),
          peer(carol, 'carol', { xpub: 'dpubCarol', state: 'roster_sent' }),
        ])}
        canAct
      />,
    );
    expect(current().textContent).toContain('Cosigners compare and confirm');
    expect(current().textContent).toContain('Compare the 16 words below with every cosigner.');
    expect(current().textContent).toContain('Waiting for carol.');
  });
});

describe('SetupProgress for a cosigner', () => {
  const members = (over: Partial<MsigPeer> = {}) => [
    peer(alice, 'alice', { xpub: 'dpubAlice', attestSig: 'sigAlice', state: 'accepted' }),
    peer(carol, 'carol', { xpub: 'dpubCarol', state: 'accepted', ...over }),
  ];

  it('starts at joining', () => {
    render(<SetupProgress rec={wallet('cosigner', 'invited', [peer(alice, 'alice')])} canAct />);
    expect(current().textContent).toContain('You join');
  });

  it('waits for everyone to join and the initiator to sign', () => {
    render(<SetupProgress rec={wallet('cosigner', 'accepted', [peer(alice, 'alice')])} canAct />);
    expect(current().textContent).toContain('alice checks the keys and signs');
    expect(current().textContent).toContain('Waiting for everyone to join and for alice to sign.');
  });

  it('asks the cosigner to compare and confirm', () => {
    render(<SetupProgress rec={wallet('cosigner', 'confirming', members())} canAct />);
    expect(current().textContent).toContain('You compare and confirm');
  });

  it('names the cosigners it has not heard a confirmation from', () => {
    render(<SetupProgress rec={wallet('cosigner', 'attested', members())} canAct />);
    expect(current().textContent).toContain('Everyone confirms');
    expect(current().textContent).toContain('Waiting to hear from carol.');
  });

  it('waits for the initiator to pass the confirmations on when every other member is heard', () => {
    render(<SetupProgress rec={wallet('cosigner', 'attested', members({ attestSig: 'sigCarol' }))} canAct />);
    expect(current().textContent).toContain("Waiting for everyone's confirmations to arrive from any member.");
  });

  it('asks for a wallet switch to finish when another wallet is active', () => {
    render(<SetupProgress rec={wallet('cosigner', 'pending_import', members())} canAct={false} />);
    expect(current().textContent).toContain('Ready to receive');
    expect(current().textContent).toContain('Switch to this wallet to finish.');
  });
});
