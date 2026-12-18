import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import type { MsigWallet } from '../../../services/msigApi';

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, restoreMsigWallet: vi.fn() };
});

import { RestoreModal } from './RestoreModal';
import { restoreMsigWallet } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const now = Math.floor(Date.now() / 1000);
const restored = { tempId: 'restored-round', label: 'household', m: 2, n: 2, network: 'mainnet', role: 'cosigner', status: 'active', peers: [], createdAt: now, updatedAt: now } as MsigWallet;
const card = JSON.stringify({ cardVersion: 3, derivationScheme: 'dcrpulse-msig-hd-1', record: { tempId: 'restored-round' } });

// fileOf builds a File the way a browser hands it over; jsdom lacks text().
const fileOf = (content: string, name: string) => {
  const file = new File([content], name, { type: 'application/json' });
  Object.defineProperty(file, 'text', { value: async () => content });
  return file;
};

const Where = () => {
  const loc = useLocation();
  return <p data-testid="where">{loc.pathname}</p>;
};

const open = () => {
  const onRestored = vi.fn();
  const onClose = vi.fn();
  const { container } = render(
    <MemoryRouter initialEntries={['/wallet/shared']}>
      <Routes>
        <Route
          path="*"
          element={
            <>
              <RestoreModal onClose={onClose} onRestored={onRestored} />
              <Where />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  );
  const pick = (file: File) => {
    const input = document.body.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(input, { target: { files: [file] } });
  };
  return { container, onRestored, onClose, pick };
};

describe('RestoreModal', () => {
  it('says what a card is before asking for one', () => {
    open();
    expect(screen.getByRole('dialog', { name: 'Restore from a backup card' })).toBeTruthy();
    expect(screen.getByText(/The card holds no seed and cannot spend\./)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Choose a backup card/ })).toBeTruthy();
  });

  it('turns away a file that is not a card', async () => {
    const { pick } = open();
    pick(fileOf('not json at all', 'notes.txt'));
    expect(await screen.findByText('This file is not a shared wallet backup card.')).toBeTruthy();
    pick(fileOf(JSON.stringify({ hello: 'world' }), 'other.json'));
    expect(await screen.findByText('This file is not a shared wallet backup card.')).toBeTruthy();
    expect(restoreMsigWallet).not.toHaveBeenCalled();
  });

  it('shows the work while it restores, then opens the restored wallet', async () => {
    let finish: (rec: MsigWallet) => void = () => {};
    vi.mocked(restoreMsigWallet).mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)));
    const { pick, onRestored, onClose } = open();
    pick(fileOf(card, 'card.json'));
    expect(await screen.findByText("Restoring. Importing this wallet's addresses can take a minute.")).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Choose a backup card/ })).toBeNull();
    finish(restored);
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/restored-round'));
    expect(onRestored).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });

  it('asks for the passphrase when the account must be recreated, and keeps asking after a wrong one', async () => {
    vi.mocked(restoreMsigWallet)
      .mockRejectedValueOnce({ response: { status: 401, data: 'the wallet passphrase is needed' } })
      .mockRejectedValueOnce({ response: { status: 401, data: 'Wrong passphrase' } })
      .mockResolvedValueOnce(restored);
    const { pick } = open();
    pick(fileOf(card, 'card.json'));
    expect(await screen.findByRole('dialog', { name: "Recreate the wallet's account" })).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'nope' } });
    fireEvent.click(screen.getByRole('button', { name: 'Restore' }));
    expect(await screen.findByText('Wrong passphrase')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Restore' }));
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/restored-round'));
    expect(vi.mocked(restoreMsigWallet).mock.calls[2][1]).toBe('pass');
  });

  it('shows why a card was refused', async () => {
    vi.mocked(restoreMsigWallet).mockRejectedValueOnce({ response: { status: 400, data: 'this shared wallet is already restored here' } });
    const { pick } = open();
    pick(fileOf(card, 'card.json'));
    expect(await screen.findByText('this shared wallet is already restored here')).toBeTruthy();
    expect(screen.getByTestId('where').textContent).toBe('/wallet/shared');
  });
});
