import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { WalletStatus } from './WalletStatus';

vi.mock('./InsecureRpcWarning', () => ({ InsecureRpcWarning: () => null }));

afterEach(cleanup);

type Props = Parameters<typeof WalletStatus>[0];
const renderCard = (props: Props) => render(<MemoryRouter><WalletStatus {...props} /></MemoryRouter>);
const subtitle = () => screen.getByText('Wallet Status').nextElementSibling?.textContent;
const reason = 'Wallet not available: connection refused';

describe('WalletStatus when dcrwallet does not answer', () => {
  it('says the wallet is unavailable, not that no xpub was imported', () => {
    renderCard({ status: 'no_wallet' });
    expect(screen.getByText('Wallet Unavailable')).toBeTruthy();
    expect(screen.queryByText(/No Xpub Imported/)).toBeNull();
    expect(subtitle()).toBe('dcrwallet');
  });

  it("shows dcrwallet's reason", () => {
    renderCard({ status: 'no_wallet', message: reason });
    expect(screen.getByText(reason)).toBeTruthy();
  });

  it('keeps the reason line to the unavailable state', () => {
    renderCard({ status: 'synced', version: 'v2.1.7', message: 'Fully synced' });
    expect(screen.queryByText('Fully synced')).toBeNull();
  });
});

describe('WalletStatus subtitle', () => {
  it('names the dcrwallet version', () => {
    renderCard({ status: 'synced', version: 'v2.1.7' });
    expect(subtitle()).toBe('dcrwallet v2.1.7');
  });

  it('marks a watch-only wallet', () => {
    renderCard({ status: 'synced', version: 'v2.1.7', isWatchOnly: true });
    expect(subtitle()).toBe('Watch-only • dcrwallet v2.1.7');
  });
});
