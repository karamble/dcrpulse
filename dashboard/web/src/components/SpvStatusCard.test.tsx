import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SpvStatusCard } from './SpvStatusCard';
import { getSyncProgress, getWalletStatus } from '../services/api';

vi.mock('../services/api', () => ({ getSyncProgress: vi.fn(), getWalletStatus: vi.fn() }));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe('SpvStatusCard', () => {
  it("shows the wallet's sync, peers and latest block", async () => {
    vi.mocked(getSyncProgress).mockResolvedValue({ peerCount: 8 } as Awaited<ReturnType<typeof getSyncProgress>>);
    vi.mocked(getWalletStatus).mockResolvedValue({ syncHeight: 1141700, syncMessage: 'Fully synced' } as Awaited<ReturnType<typeof getWalletStatus>>);
    render(<SpvStatusCard />);
    expect(await screen.findByText('Fully synced')).toBeTruthy();
    expect(screen.getByText('8')).toBeTruthy();
    expect(screen.getByText((1141700).toLocaleString())).toBeTruthy();
  });
});
