import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProposalList } from './ProposalList';
import type { MsigProposal, MsigWallet } from '../../../services/msigApi';

afterEach(cleanup);

const now = Math.floor(Date.now() / 1000);
const recipient = 'DsRecipientAddressForTheApprovalCard';
const changeAddr = 'DcChangeAddressOfTheSharedWallet';

const wallet = (m = 2): MsigWallet => ({
  tempId: 'wallet-1', label: 'shared', m, n: 3, network: 'mainnet',
  role: 'cosigner', status: 'active', peers: [], createdAt: now, updatedAt: now,
});

const proposal = (over: Partial<MsigProposal>): MsigProposal => ({
  txid: 'ab'.repeat(32), role: 'cosigner', status: 'incoming', rawTx: '', sigCount: 1,
  inputs: [{ txid: 'cd'.repeat(32), vout: 0, tree: 0, atoms: 300_000_000 }],
  outputs: [
    { address: recipient, atoms: 100_000_000, isChange: false },
    { address: changeAddr, atoms: 199_990_000, isChange: true },
  ],
  feeAtoms: 10_000, fromNick: 'alice', note: 'rent', createdAt: now, updatedAt: now,
  ...over,
});

const renderList = (p: MsigProposal, { m = 2, canAct = true } = {}) =>
  render(
    <MemoryRouter>
      <ProposalList wallet={wallet(m)} proposals={[p]} canAct={canAct} onChanged={() => {}} />
    </MemoryRouter>,
  );

const openApproval = () => {
  fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
  return within(screen.getByRole('dialog', { name: 'Approve this payment' }));
};

describe('ProposalList shows the whole spend', () => {
  it('lists change instead of hiding it', () => {
    renderList(proposal({}));
    expect(screen.getByLabelText(changeAddr)).toBeTruthy();
    expect(screen.getByText('Change, back to this wallet')).toBeTruthy();
    expect(screen.getByLabelText(recipient)).toBeTruthy();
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

describe('ProposalList approval dialog', () => {
  it('shows every address whole and what the approval adds up to', () => {
    renderList(proposal({}));
    const dialog = openApproval();
    expect(dialog.getByText('Approve this payment')).toBeTruthy();
    expect(dialog.getByLabelText(recipient)).toBeTruthy();
    expect(dialog.getByLabelText(changeAddr)).toBeTruthy();
    expect(dialog.getByText('alice')).toBeTruthy();
    expect(dialog.getByText('0.00010000 DCR')).toBeTruthy();
    expect(dialog.getByText('3.00000000 DCR')).toBeTruthy();
    expect(dialog.getByText(/Note from alice:/).parentElement?.textContent).toContain('rent');
    expect(dialog.getByRole('button', { name: 'Approve payment' })).toBeTruthy();
  });

  it('says the approval completes the payment when it is the last signature', () => {
    renderList(proposal({ sigCount: 1 }), { m: 2 });
    const line = openApproval().getByText(/Your approval is signature 2 of 2\./).textContent ?? '';
    expect(line).toContain('This completes the payment. It goes back to alice, whose dashboard sends it to the network.');
  });

  it('says the request moves on when more signatures are needed', () => {
    renderList(proposal({ sigCount: 1 }), { m: 3 });
    const line = openApproval().getByText(/Your approval is signature 2 of 3\./).textContent ?? '';
    expect(line).toContain('It goes back to alice, who then asks the next cosigner.');
    expect(line).not.toContain('completes the payment');
  });

  it('offers no approve or decline while another wallet is active', () => {
    renderList(proposal({}), { canAct: false });
    expect(screen.getByText('Needs your approval')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
  });

  it('offers no cancel on a payment of its own while another wallet is active', () => {
    renderList(proposal({ role: 'initiator', status: 'collecting' }), { canAct: false });
    expect(screen.queryByRole('button', { name: 'Cancel payment' })).toBeNull();
  });
});
