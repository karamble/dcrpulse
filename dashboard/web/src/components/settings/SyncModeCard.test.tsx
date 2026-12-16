import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { SyncModeCard } from './SyncModeCard';
import { getChainMode, setChainMode, type ChainModeStatus } from '../../services/api';

const confirm = vi.fn();
vi.mock('../common/DialogProvider', () => ({ useConfirm: () => confirm }));
vi.mock('../../services/api', () => ({ getChainMode: vi.fn(), setChainMode: vi.fn() }));

const status = (over: Partial<ChainModeStatus> = {}): ChainModeStatus => ({
  mode: 'full', handover: false, dcrdSynced: true, walletSync: 'rpc', ...over,
});

beforeEach(() => {
  vi.mocked(getChainMode).mockResolvedValue(status());
  confirm.mockResolvedValue(true);
});
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const option = (name: RegExp) => screen.getByRole('button', { name });

const renderCard = () =>
  render(
    <MemoryRouter initialEntries={['/wallet/settings/wallet']}>
      <Routes>
        <Route path="/wallet/settings/wallet" element={<SyncModeCard redirectDelayMs={0} />} />
        <Route path="/wallet" element={<div>wallet page</div>} />
      </Routes>
    </MemoryRouter>,
  );

describe('SyncModeCard', () => {
  it('marks the running mode as active', async () => {
    renderCard();
    await screen.findByText('Active');
    expect(option(/^Full node/).getAttribute('aria-pressed')).toBe('true');
    expect(option(/^SPV/).getAttribute('aria-pressed')).toBe('false');
  });

  it('switches to SPV after the restart warning and goes to the wallet page', async () => {
    vi.mocked(setChainMode).mockResolvedValue(status({ mode: 'spv', walletSync: 'spv' }));
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^SPV/));
    expect(await screen.findByText('wallet page')).toBeTruthy();
    expect(setChainMode).toHaveBeenCalledWith('spv');
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ title: 'Switch to SPV?' }));
  });

  it('stays on the settings page when switching to the full node', async () => {
    vi.mocked(getChainMode).mockResolvedValue(status({ mode: 'spv', walletSync: 'spv' }));
    vi.mocked(setChainMode).mockResolvedValue(status());
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^Full node/));
    await vi.waitFor(() => expect(option(/^Full node/).getAttribute('aria-pressed')).toBe('true'));
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByText('wallet page')).toBeNull();
  });

  it('confirms the full node once the wallet syncs from it', async () => {
    vi.mocked(getChainMode).mockResolvedValue(status({ mode: 'spv', walletSync: 'spv' }));
    vi.mocked(setChainMode).mockResolvedValue(status());
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^Full node/));
    expect(await screen.findByText(/Full node active/)).toBeTruthy();
  });

  it('confirms nothing yet while the full node still catches up', async () => {
    vi.mocked(getChainMode).mockResolvedValue(status({ mode: 'spv', walletSync: 'spv' }));
    vi.mocked(setChainMode).mockResolvedValue(status({ handover: true, dcrdSynced: false, walletSync: 'spv' }));
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^Full node/));
    expect(await screen.findByText(/uses SPV until the node has caught up/)).toBeTruthy();
    expect(screen.queryByText(/Full node active/)).toBeNull();
  });

  it('changes nothing when the warning is declined', async () => {
    confirm.mockResolvedValue(false);
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^SPV/));
    await vi.waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(setChainMode).not.toHaveBeenCalled();
  });

  it('does nothing for the mode already running', async () => {
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^Full node/));
    expect(confirm).not.toHaveBeenCalled();
  });

  it('shows why a switch was refused', async () => {
    vi.mocked(setChainMode).mockRejectedValue({ response: { data: 'stop the privacy mixer or ticket autobuyer before changing the sync mode' } });
    renderCard();
    await screen.findByText('Active');
    fireEvent.click(option(/^SPV/));
    expect(await screen.findByText(/stop the privacy mixer/)).toBeTruthy();
  });

  it('says the wallet waits on SPV while the full node catches up', async () => {
    vi.mocked(getChainMode).mockResolvedValue(status({ handover: true, dcrdSynced: false, walletSync: 'spv' }));
    renderCard();
    expect(await screen.findByText(/uses SPV until the node has caught up/)).toBeTruthy();
  });

  it('says nothing about a handover on a synced full node', async () => {
    renderCard();
    await screen.findByText('Active');
    expect(screen.queryByText(/uses SPV until the node has caught up/)).toBeNull();
  });
});
