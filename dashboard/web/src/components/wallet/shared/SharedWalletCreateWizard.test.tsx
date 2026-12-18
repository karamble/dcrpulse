import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';

vi.mock('../../../services/bisonrelayApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/bisonrelayApi')>();
  return {
    ...mod,
    getBisonrelayStatus: vi.fn(async () => ({ stage: 'ready', lastUpdated: new Date().toISOString() })),
    getBisonrelayContacts: vi.fn(async () => [
      { id: { nick: 'bob', identity: 'bb'.repeat(32) } },
      { id: { nick: 'carol', identity: 'cc'.repeat(32) } },
    ]),
  };
});

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, createMsigWallet: vi.fn(async () => ({ tempId: 'new-round' })) };
});

import { SharedWalletCreateWizard } from './SharedWalletCreateWizard';
import { DialogProvider } from '../../common/DialogProvider';
import { createMsigWallet } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const Where = () => {
  const loc = useLocation();
  return <p data-testid="where">{loc.pathname + loc.hash}</p>;
};

const open = (onClose: () => void = () => {}) =>
  render(
    <DialogProvider>
      <MemoryRouter initialEntries={['/wallet/shared']}>
        <Routes>
          <Route
            path="*"
            element={
              <>
                <SharedWalletCreateWizard onClose={onClose} onCreated={() => {}} />
                <Where />
              </>
            }
          />
        </Routes>
      </MemoryRouter>
    </DialogProvider>,
  );

const next = () => fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
const heading = () => screen.getByRole('heading', { name: /^Step \d of 3/ });

// toReview walks to the review step over Bison Relay with the given contacts.
const toReview = async (nicks: string[]) => {
  open();
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'household' } });
  await waitFor(() => expect(screen.getByRole('radio', { name: /Bison Relay/ }).getAttribute('aria-checked')).toBe('true'));
  next();
  for (const nick of nicks) fireEvent.click(await screen.findByRole('checkbox', { name: new RegExp(nick) }));
  next();
};

describe('SharedWalletCreateWizard steps', () => {
  it('asks for the name first, the cosigners second and the signatures last', async () => {
    open();
    expect(heading().textContent).toBe('Step 1 of 3: Name and coordination');
    expect(screen.queryByText('Signatures required')).toBeNull();
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'household' } });
    next();
    expect(heading().textContent).toBe('Step 2 of 3: Cosigners');
    expect(document.activeElement).toBe(heading());
    fireEvent.click(await screen.findByRole('checkbox', { name: /bob/ }));
    next();
    expect(heading().textContent).toBe('Step 3 of 3: Signatures and review');
    expect(document.activeElement).toBe(heading());
    expect(screen.getByText('Signatures required')).toBeTruthy();
  });

  it('offers one choice per member and says what it means', async () => {
    await toReview(['bob', 'carol']);
    const choices = screen.getAllByRole('radio').filter((r) => /^\d$/.test(r.textContent ?? ''));
    expect(choices.map((c) => c.textContent)).toEqual(['1', '2', '3']);
    expect(screen.getByText('Any 2 of 3 members can spend.')).toBeTruthy();
    expect(screen.queryByText(/Any one member can spend alone/)).toBeNull();
    expect(screen.queryByText(/Every member must sign/)).toBeNull();
  });

  it('warns when one member could spend alone', async () => {
    await toReview(['bob', 'carol']);
    fireEvent.click(screen.getByRole('radio', { name: '1' }));
    expect(screen.getByText('Any 1 of 3 members can spend.')).toBeTruthy();
    expect(screen.getByText(/Any one member can spend alone\. Pick at least 2 to require agreement\./)).toBeTruthy();
  });

  it('warns when every member must sign', async () => {
    await toReview(['bob', 'carol']);
    fireEvent.click(screen.getByRole('radio', { name: '3' }));
    expect(screen.getByText(/If one member loses their key or stops answering, the funds/)).toBeTruthy();
  });

  it('lists you with the cosigners and what happens next', async () => {
    await toReview(['bob']);
    expect(screen.getByText('You')).toBeTruthy();
    expect(screen.getByText('bob')).toBeTruthy();
    expect(screen.getByText('What happens next')).toBeTruthy();
    expect(screen.getByText('Each cosigner accepts.')).toBeTruthy();
  });
});

describe('SharedWalletCreateWizard landing', () => {
  const create = async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Send invitations' }));
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create and invite' }));
  };

  it('opens the new wallet with the threshold picked', async () => {
    await toReview(['bob', 'carol']);
    fireEvent.click(screen.getByRole('radio', { name: '3' }));
    await create();
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/new-round'));
    expect(vi.mocked(createMsigWallet).mock.calls[0][1]).toBe(3);
  });

  it('opens a manual wallet at its Coordination card', async () => {
    open();
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'household' } });
    fireEvent.click(screen.getByRole('radio', { name: /Manual exchange/ }));
    next();
    fireEvent.change(screen.getByLabelText('Cosigner 1 name'), { target: { value: 'bob' } });
    next();
    fireEvent.click(screen.getByRole('button', { name: 'Create wallet' }));
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create and invite' }));
    await waitFor(() =>
      expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/new-round#coordination'),
    );
  });
});

describe('SharedWalletCreateWizard failures', () => {
  it('closes the passphrase dialog and shows a failure that is not the passphrase', async () => {
    vi.mocked(createMsigWallet).mockRejectedValueOnce({ response: { status: 400, data: 'this wallet is still discovering its accounts' } });
    await toReview(['bob']);
    fireEvent.click(screen.getByRole('button', { name: 'Send invitations' }));
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Create and invite' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Create the shared wallet' })).toBeNull());
    expect(screen.getByText('this wallet is still discovering its accounts')).toBeTruthy();
    expect(screen.getByTestId('where').textContent).toBe('/wallet/shared');
  });
});

describe('SharedWalletCreateWizard closing', () => {
  it('closes at once while nothing is filled in', () => {
    const onClose = vi.fn();
    open(onClose);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('asks before discarding what was filled in', async () => {
    const onClose = vi.fn();
    open(onClose);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'household' } });
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    const dialog = screen.getByRole('dialog', { name: 'Discard this shared wallet?' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Keep editing' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Discard this shared wallet?' })).toBeNull());
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(onClose).not.toHaveBeenCalled();
    expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('household');

    fireEvent.keyDown(window, { key: 'Escape' });
    fireEvent.click(within(screen.getByRole('dialog', { name: 'Discard this shared wallet?' })).getByRole('button', { name: 'Discard' }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });
});
