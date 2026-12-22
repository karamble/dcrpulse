import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { FullNodeGate } from './FullNodeGate';
import { getChainMode, type ChainModeStatus } from '../../services/api';
import { resetChainModeCache } from '../../hooks/useChainMode';

vi.mock('../../services/api', () => ({ getChainMode: vi.fn() }));

const mode = (m: 'full' | 'spv') =>
  vi.mocked(getChainMode).mockResolvedValue({ mode: m, handover: false, dcrdSynced: m === 'full', walletSync: m === 'spv' ? 'spv' : 'rpc' } as ChainModeStatus);

beforeEach(() => resetChainModeCache());
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const gate = () =>
  render(
    <MemoryRouter>
      <FullNodeGate feature="The block explorer"><div>explorer page</div></FullNodeGate>
    </MemoryRouter>,
  );

describe('FullNodeGate', () => {
  it('shows the page on a full node', async () => {
    mode('full');
    gate();
    expect(await screen.findByText('explorer page')).toBeTruthy();
    expect(screen.queryByText(/needs the full node/)).toBeNull();
  });

  it('says the feature needs the full node in SPV mode, with the way to switch', async () => {
    mode('spv');
    gate();
    expect(await screen.findByText('The block explorer needs the full node')).toBeTruthy();
    expect(screen.queryByText('explorer page')).toBeNull();
    expect(screen.getByRole('link', { name: 'Switch in Settings' }).getAttribute('href')).toBe('/wallet/settings/wallet');
  });

  it('renders nothing until the mode is known', () => {
    vi.mocked(getChainMode).mockReturnValue(new Promise(() => {}));
    gate();
    expect(screen.queryByText('explorer page')).toBeNull();
    expect(screen.queryByText(/needs the full node/)).toBeNull();
  });

  it('falls back to showing the page instead of blanking forever if getChainMode fails', async () => {
    vi.mocked(getChainMode).mockRejectedValueOnce(new Error('network error'));
    gate();
    expect(await screen.findByText('explorer page')).toBeTruthy();
  });
});
