import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProposalList } from './ProposalList';
import type { MsigProposal, MsigWallet } from '../../../services/msigApi';

afterEach(cleanup);

const now = Math.floor(Date.now() / 1000);
const recipient = 'DsRecipientAddressForTheApprovalCard';
const changeAddr = 'DcChangeAddressOfTheSharedWallet';

const wallet: MsigWallet = {
  tempId: 'wallet-1', label: 'shared', m: 2, n: 3, network: 'mainnet',
  role: 'cosigner', status: 'active', peers: [], createdAt: now, updatedAt: now,
};

const proposal = (over: Partial<MsigProposal>): MsigProposal => ({
  txid: 'ab'.repeat(32), role: 'cosigner', status: 'incoming', rawTx: '', sigCount: 1,
  inputs: [{ txid: 'cd'.repeat(32), vout: 0, tree: 0, atoms: 300_000_000 }],
  outputs: [
    { address: recipient, atoms: 100_000_000, isChange: false },
    { address: changeAddr, atoms: 199_990_000, isChange: true },
  ],
  feeAtoms: 10_000, fromNick: 'alice', createdAt: now, updatedAt: now,
  ...over,
});

const renderList = (p: MsigProposal) =>
  render(
    <MemoryRouter>
      <ProposalList wallet={wallet} proposals={[p]} onChanged={() => {}} />
    </MemoryRouter>,
  );

describe('ProposalList shows the whole spend', () => {
  it('lists change instead of hiding it', () => {
    renderList(proposal({}));
    expect(screen.getByText(changeAddr)).toBeTruthy();
    expect(screen.getByText(/change, back to this wallet/)).toBeTruthy();
    expect(screen.getByText(recipient)).toBeTruthy();
  });

  it('says what the payment takes from the shared funds', () => {
    renderList(proposal({}));
    const summary = screen.getByText(/Takes 3\.00000000 DCR from the shared funds/).textContent ?? '';
    expect(summary).toContain('1.00000000 DCR to recipients');
    expect(summary).toContain('1.99990000 DCR back as change');
    expect(summary).toContain('0.00010000 DCR fee');
  });

  it('labels a request that ran out of time as expired', () => {
    renderList(proposal({ status: 'expired' }));
    expect(screen.getByText('Expired')).toBeTruthy();
  });

  it('leaves the summary out when the record carries no inputs', () => {
    renderList(proposal({ inputs: [] }));
    expect(screen.queryByText(/from the shared funds/)).toBeNull();
  });
});
