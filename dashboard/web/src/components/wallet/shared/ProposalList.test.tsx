import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import type { MsigProposal, MsigWallet } from '../../../services/msigApi';

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    signMsigProposal: vi.fn(async () => {}),
    rejectMsigProposal: vi.fn(async () => {}),
    abortMsigProposal: vi.fn(async () => {}),
  };
});

import { ProposalList, type MsigChain } from './ProposalList';
import { DialogProvider } from '../../common/DialogProvider';
import { abortMsigProposal, rejectMsigProposal, signMsigProposal } from '../../../services/msigApi';
import { formatDuration } from '../../../utils/date';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const now = Math.floor(Date.now() / 1000);
const recipient = 'DsRecipientAddressForTheApprovalCard';
const changeAddr = 'DcChangeAddressOfTheSharedWallet';

const wallet = (m = 2): MsigWallet => ({
  tempId: 'wallet-1', label: 'shared', m, n: 3, network: 'mainnet',
  role: 'cosigner', status: 'active', peers: [], createdAt: now, updatedAt: now,
});

let seq = 0;
const proposal = (over: Partial<MsigProposal>): MsigProposal => ({
  txid: (seq++).toString(16).padStart(2, '0').repeat(32), role: 'cosigner', status: 'incoming', rawTx: '',
  sigCount: 1,
  inputs: [{ txid: 'cd'.repeat(32), vout: 0, tree: 0, atoms: 300_000_000 }],
  outputs: [
    { address: recipient, atoms: 100_000_000, isChange: false },
    { address: changeAddr, atoms: 199_990_000, isChange: true },
  ],
  feeAtoms: 10_000, fromNick: 'alice', note: 'rent', createdAt: now, updatedAt: now,
  ...over,
});

const renderList = (ps: MsigProposal | MsigProposal[], { m = 2, canAct = true, chain = {} as MsigChain } = {}) =>
  render(
    <DialogProvider>
      <MemoryRouter>
        <ProposalList wallet={wallet(m)} proposals={Array.isArray(ps) ? ps : [ps]} canAct={canAct} chain={chain} onChanged={() => {}} />
      </MemoryRouter>
    </DialogProvider>,
  );

const openApproval = () => {
  fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
  return within(screen.getByRole('dialog', { name: 'Approve this payment' }));
};

const approveWith = (pass: string) => {
  fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: pass } });
  fireEvent.click(screen.getByRole('button', { name: 'Approve payment' }));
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

  it('labels a request that ran out of time as expired and says what that means', () => {
    renderList(proposal({ status: 'expired' }));
    fireEvent.click(screen.getByText('Ended requests (1)'));
    expect(screen.getByText('Expired')).toBeTruthy();
    expect(screen.getByText('It can no longer go through. Create it again if it is still needed.')).toBeTruthy();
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
    expect(dialog.getByLabelText(recipient)).toBeTruthy();
    expect(dialog.getByLabelText(changeAddr)).toBeTruthy();
    expect(dialog.getByText('alice')).toBeTruthy();
    expect(dialog.getByText('0.00010000 DCR')).toBeTruthy();
    expect(dialog.getByText('3.00000000 DCR')).toBeTruthy();
    expect(dialog.getByText(/Note from alice:/).parentElement?.textContent).toContain('rent');
  });

  it('says the approval completes the payment when it is the last signature', () => {
    renderList(proposal({ sigCount: 1 }), { m: 2 });
    const line = openApproval().getByText(/Your approval is signature 2 of 2\./).textContent ?? '';
    expect(line).toContain('This completes the payment. It goes back to alice');
  });

  it('says the request moves on when more signatures are needed', () => {
    renderList(proposal({ sigCount: 1 }), { m: 3 });
    const line = openApproval().getByText(/Your approval is signature 2 of 3\./).textContent ?? '';
    expect(line).toContain('who then asks the next cosigner');
  });

  it('keeps the dialog open on a wrong passphrase', async () => {
    vi.mocked(signMsigProposal).mockRejectedValueOnce({ response: { status: 401, data: 'Wrong passphrase' } });
    renderList(proposal({}));
    openApproval();
    approveWith('nope');
    expect(await screen.findByText('Wrong passphrase')).toBeTruthy();
    expect(screen.getByRole('dialog', { name: 'Approve this payment' })).toBeTruthy();
    expect((screen.getByLabelText('Wallet passphrase') as HTMLInputElement).value).toBe('');
  });

  it('closes the dialog and reports any other failure on the page', async () => {
    vi.mocked(signMsigProposal).mockRejectedValueOnce({ response: { status: 400, data: 'this payment request is no longer open' } });
    renderList(proposal({}));
    openApproval();
    approveWith('pass');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Approve this payment' })).toBeNull());
    expect(screen.getByRole('alert').textContent).toContain('this payment request is no longer open');
  });

  it('offers no approve or decline while another wallet is active', () => {
    renderList(proposal({}), { canAct: false });
    expect(screen.getByText('Needs your approval')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
  });
});

describe('ProposalList confirmations', () => {
  it('declines with a reason sent to the proposer', async () => {
    const p = proposal({});
    renderList(p);
    fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
    const dialog = within(screen.getByRole('dialog', { name: 'Decline this payment?' }));
    expect(dialog.getByText(/alice is told, and the request moves on to the next cosigner/)).toBeTruthy();
    const reason = dialog.getByLabelText('Reason, sent to alice (optional)') as HTMLInputElement;
    expect(reason.maxLength).toBe(200);
    fireEvent.change(reason, { target: { value: 'wrong amount' } });
    fireEvent.click(dialog.getByRole('button', { name: 'Decline payment' }));
    await waitFor(() => expect(rejectMsigProposal).toHaveBeenCalledWith('wallet-1', p.txid, 'wrong amount'));
  });

  it('asks before cancelling a payment of its own', async () => {
    const p = proposal({ role: 'initiator', status: 'collecting' });
    renderList(p);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel payment' }));
    const dialog = within(screen.getByRole('dialog', { name: 'Cancel this payment?' }));
    fireEvent.click(dialog.getByRole('button', { name: 'Keep it' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Cancel this payment?' })).toBeNull());
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(abortMsigProposal).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel payment' }));
    fireEvent.click(within(screen.getByRole('dialog', { name: 'Cancel this payment?' })).getByRole('button', { name: 'Cancel payment' }));
    await waitFor(() => expect(abortMsigProposal).toHaveBeenCalledWith('wallet-1', p.txid));
  });

  it('offers no cancel on a payment of its own while another wallet is active', () => {
    renderList(proposal({ role: 'initiator', status: 'collecting' }), { canAct: false });
    expect(screen.queryByRole('button', { name: 'Cancel payment' })).toBeNull();
  });
});

describe('ProposalList order and tracking', () => {
  it('puts requests waiting for approval first and folds ended ones away', () => {
    const done = proposal({ role: 'initiator', status: 'expired', note: 'old' });
    const mine = proposal({ role: 'initiator', status: 'collecting', note: 'mine' });
    const ask = proposal({ note: 'theirs' });
    renderList([done, mine, ask]);
    const notes = screen.getAllByText(/^(old|mine|theirs)$/).map((n) => n.textContent);
    expect(notes).toEqual(['theirs', 'mine', 'old']);
    const past = screen.getByText('Ended requests (1)').closest('details') as HTMLElement;
    expect(past.hasAttribute('open')).toBe(false);
    expect(within(past).getByText('old')).toBeTruthy();
  });

  it('says when each cosigner was asked and when the answer is due', () => {
    const deadline = now + 21 * 3600 + 30;
    renderList(
      proposal({
        role: 'initiator', status: 'collecting',
        queue: [
          { uid: 'aa'.repeat(32), nick: 'bob', state: 'timeout' },
          { uid: 'bb'.repeat(32), nick: 'carol', state: 'sent', sentAt: now - 3 * 3600, deadline },
        ],
      }),
    );
    expect(screen.getByText('Did not answer in time')).toBeTruthy();
    expect(screen.getByText(`Asked 3h ago. Answer due in ${formatDuration(deadline - Math.floor(Date.now() / 1000))}.`)).toBeTruthy();
  });

  it('tells a cosigner when the request arrived and when it expires', () => {
    const chain = { tipHeight: 1276, blockSeconds: 300 };
    renderList(proposal({ createdAt: now - 2 * 3600, expiryHeight: 1288 }), { chain });
    expect(screen.getByText('Received 2h ago.')).toBeTruthy();
    expect(screen.getByText('Expires at block 1288, in about 1h 0m.')).toBeTruthy();
  });

  it('leaves sent payments to the history and keeps the requests', () => {
    const sent = proposal({ role: 'initiator', status: 'broadcast', note: 'sent' });
    const confirmed = proposal({ role: 'cosigner', status: 'confirmed', note: 'confirmed' });
    const open = proposal({ role: 'initiator', status: 'collecting', note: 'open' });
    renderList([sent, confirmed, open]);
    expect(screen.getByText('open')).toBeTruthy();
    expect(screen.queryByText('sent')).toBeNull();
    expect(screen.queryByText('confirmed')).toBeNull();
    expect(screen.getByText('Payment ID')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Copy payment ID' })).toBeTruthy();
  });

  it('says where sent payments went when no request is in progress', () => {
    renderList([proposal({ role: 'initiator', status: 'confirmed' })]);
    expect(screen.getByText(/No payment requests in progress\. Sent payments are listed in the history\./)).toBeTruthy();
  });

  it('explains why a payment stopped in plain words', () => {
    renderList(proposal({ role: 'initiator', status: 'aborted', reason: 'cancelled locally' }));
    fireEvent.click(screen.getByText('Ended requests (1)'));
    expect(screen.getByText('You cancelled this payment.')).toBeTruthy();
  });
});

describe('ProposalList payments known only from their sent notice', () => {
  it('leaves them to the history instead of failing on their missing details', () => {
    const notice = proposal({
      status: 'broadcast', noticeOnly: true, inputs: null, outputs: null, rawTx: '', sigCount: 0, feeAtoms: 0,
      fromNick: 'bob', note: 'from bob',
    });
    renderList([notice, proposal({ note: 'theirs' })]);
    expect(screen.queryByText('from bob')).toBeNull();
    expect(screen.getByText('theirs')).toBeTruthy();
  });

  it('renders a request without outputs instead of failing', () => {
    renderList(proposal({ status: 'collecting', role: 'initiator', outputs: null, inputs: null, note: 'bare' }));
    expect(screen.getByText('bare')).toBeTruthy();
  });
});

describe('ProposalList sending', () => {
  it('says why the network refused a fully signed payment', () => {
    renderList(proposal({
      role: 'initiator', status: 'ready',
      broadcastError: 'tried to spend transaction 56c0e606 before required maturity of 256 blocks',
    }));
    expect(screen.getByText(/The network refused it: tried to spend transaction 56c0e606 before required maturity/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Send now' })).toBeTruthy();
  });

  it('says a cosigner who approved waits for the proposer to send it', () => {
    renderList(proposal({ role: 'cosigner', status: 'signed', fromNick: 'shadydee' }));
    expect(screen.getByText('Waiting for shadydee to send it.')).toBeTruthy();
  });

  it('shows no refusal once nothing was refused', () => {
    renderList(proposal({ role: 'initiator', status: 'ready' }));
    expect(screen.queryByText(/The network refused it/)).toBeNull();
  });
});
