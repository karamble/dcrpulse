import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';

let watchOnly = false;

vi.mock('../../services/api', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../services/api')>();
  return {
    ...mod,
    listWallets: vi.fn(async () => ({
      active: 'main',
      wallets: [{ name: 'main', active: true, isWatchOnly: watchOnly }],
    })),
  };
});

vi.mock('../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../services/msigApi')>();
  return {
    ...mod,
    getMsigPendingSummary: vi.fn(async () => ({ items: [], count: 1, approvals: 2, requests: [] })),
  };
});

vi.mock('../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

import { WalletLayout } from './WalletLayout';
import { getMsigPendingSummary } from '../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  watchOnly = false;
});

const renderLayout = () =>
  render(
    <MemoryRouter initialEntries={['/wallet']}>
      <WalletLayout />
    </MemoryRouter>,
  );

describe('WalletLayout shared wallets entry', () => {
  it('is called Shared Wallets and counts what waits on the user', async () => {
    renderLayout();
    const link = await screen.findByRole('link', { name: /Shared Wallets/ });
    expect(link.getAttribute('title')).toBe('Shared Wallets (access key h)');
    await waitFor(() => expect(link.textContent).toContain('3'));
    expect(link.textContent).toContain('3 waiting for you');
    expect(getMsigPendingSummary).toHaveBeenCalled();
  });

  it('is absent from a watch-only wallet, which polls nothing for it', async () => {
    watchOnly = true;
    renderLayout();
    expect(await screen.findByRole('link', { name: /Accounts/ })).toBeTruthy();
    expect(screen.queryByRole('link', { name: /Shared Wallets/ })).toBeNull();
    expect(getMsigPendingSummary).not.toHaveBeenCalled();
  });
});
