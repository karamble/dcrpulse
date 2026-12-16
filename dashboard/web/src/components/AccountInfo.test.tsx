import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AccountInfo } from './AccountInfo';

afterEach(cleanup);

const card = (over: Partial<Parameters<typeof AccountInfo>[0]> = {}) => (
  <AccountInfo
    accountName="default"
    totalBalance={3}
    spendableBalance={2}
    immatureBalance={0}
    unconfirmedBalance={0}
    {...over}
  />
);

describe('AccountInfo rescan', () => {
  it('asks the page to rescan from the card footer', () => {
    const onRescan = vi.fn();
    render(card({ onRescan }));
    fireEvent.click(screen.getByRole('button', { name: 'Rescan' }));
    expect(onRescan).toHaveBeenCalledTimes(1);
  });

  it('puts the button below the watch-only note', () => {
    render(card({ onRescan: vi.fn(), isWatchOnly: true }));
    const note = screen.getByText(/Watch-Only Mode:/);
    const button = screen.getByRole('button', { name: 'Rescan' });
    expect(note.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('shows no button without a rescan handler', () => {
    render(card());
    expect(screen.queryByRole('button', { name: 'Rescan' })).toBeNull();
  });
});
