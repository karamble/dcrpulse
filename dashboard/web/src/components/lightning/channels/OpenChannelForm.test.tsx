import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';

const hubUri = `${'02'.concat('aa'.repeat(32))}@hub.bisonrelay.org:9735`;

vi.mock('../../../services/lightningApi', () => ({
  getLightningPeerPresets: vi.fn(async () => ({
    presets: [{ label: 'BR Hub 1', uri: hubUri, isFallback: false }],
  })),
  openLightningChannel: vi.fn(async () => ({ fundingTxid: '00'.repeat(32), outputIndex: 0 })),
}));

vi.mock('./SearchForNodesModal', () => ({
  SearchForNodesModal: () => null,
}));

import { OpenChannelForm } from './OpenChannelForm';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('OpenChannelForm Bison Relay hub guidance', () => {
  it('explains Local funding becomes outbound balance and warns Push amount gifts DCR instead of instructing a push', async () => {
    render(
      <MemoryRouter>
        <OpenChannelForm onChannelOpened={() => {}} />
      </MemoryRouter>,
    );

    const presetsBtn = (await screen.findByRole('button', { name: /Presets/i })) as HTMLButtonElement;
    await waitFor(() => expect(presetsBtn.disabled).toBe(false));
    fireEvent.click(presetsBtn);
    fireEvent.click(screen.getByText('BR Hub 1'));

    expect(
      screen.getByText(/Local funding amount becomes your starting outbound balance for Bison Relay/i),
    ).toBeTruthy();
    expect(screen.getByText(/leave Push amount empty unless you intend to gift DCR/i)).toBeTruthy();
    expect(screen.queryByText(/plus a small Push amount so you have outbound balance/i)).toBeNull();
  });
});
