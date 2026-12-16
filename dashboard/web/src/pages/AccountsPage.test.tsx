import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { AccountsPage } from './AccountsPage';
import { getAccounts, streamRescanProgress, type AccountInfo, type SyncProgressData } from '../services/api';
import { useWalletReady } from '../hooks/useWalletReady';

vi.mock('../services/api', () => ({ getAccounts: vi.fn(), streamRescanProgress: vi.fn() }));
vi.mock('../hooks/useWalletReady', () => ({ useWalletReady: vi.fn() }));
vi.mock('../components/accounts/AccountRow', () => ({
  AccountRow: ({ account }: { account: AccountInfo }) => <div>row {account.accountName}</div>,
  isImportedAccount: () => false,
}));
vi.mock('../components/accounts/CreateAccountModal', () => ({ CreateAccountModal: () => null }));
vi.mock('../components/accounts/RenameAccountModal', () => ({ RenameAccountModal: () => null }));
vi.mock('../components/ImportXpubModal', () => ({
  ImportXpubModal: ({ isOpen, onSuccess }: { isOpen: boolean; onSuccess: () => void }) =>
    isOpen ? <button onClick={onSuccess}>finish import</button> : null,
}));

let pushRescan: (p: SyncProgressData) => void = () => {};
const stopStream = vi.fn();

beforeEach(() => {
  vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: false } as never);
  vi.mocked(getAccounts).mockResolvedValue([{ accountName: 'spending', accountNumber: 0 } as AccountInfo]);
  vi.mocked(streamRescanProgress).mockImplementation((cb) => {
    pushRescan = cb;
    return stopStream;
  });
});

afterEach(() => { cleanup(); vi.clearAllMocks(); });

const renderPage = () =>
  render(
    <MemoryRouter initialEntries={['/wallet/accounts']}>
      <Routes>
        <Route path="/wallet/accounts" element={<AccountsPage />} />
        <Route path="/wallet" element={<div>overview page</div>} />
      </Routes>
    </MemoryRouter>,
  );

const rescan = (isRescanning: boolean) =>
  act(() => pushRescan({ isRescanning, scanHeight: 0, chainHeight: 0, progress: 0, message: '' }));

describe('AccountsPage Add X-Pub', () => {
  it('sits below the account list', async () => {
    renderPage();
    const row = await screen.findByText('row spending');
    const button = screen.getByRole('button', { name: 'Add X-Pub' });
    expect(row.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('opens the import and moves to the Overview once it starts', async () => {
    renderPage();
    await screen.findByText('row spending');
    expect(screen.queryByRole('button', { name: 'finish import' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Add X-Pub' }));
    fireEvent.click(screen.getByRole('button', { name: 'finish import' }));
    expect(screen.getByText('overview page')).toBeTruthy();
  });

  it('waits while a rescan runs', async () => {
    renderPage();
    await screen.findByText('row spending');
    const button = screen.getByRole('button', { name: 'Add X-Pub' }) as HTMLButtonElement;
    expect(button.disabled).toBe(false);
    rescan(true);
    expect(button.disabled).toBe(true);
    rescan(false);
    expect(button.disabled).toBe(false);
  });

  it('closes the rescan stream when the page goes', async () => {
    const { unmount } = renderPage();
    await screen.findByText('row spending');
    unmount();
    expect(stopStream).toHaveBeenCalledTimes(1);
  });

  it('is the way to add an account on a watch-only wallet', async () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    vi.mocked(getAccounts).mockResolvedValue([]);
    renderPage();
    expect(await screen.findByText('Use "Add X-Pub" below to import one.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /New Account/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'Add X-Pub' })).toBeTruthy();
  });
});
