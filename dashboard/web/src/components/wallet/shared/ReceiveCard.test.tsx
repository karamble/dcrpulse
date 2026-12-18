import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, freshMsigAddress: vi.fn() };
});

import { ReceiveCard } from './ReceiveCard';
import { freshMsigAddress } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const first = 'DcFirstReceiveAddressOfTheWallet';
const second = 'DcSecondReceiveAddressOfTheWallet';
const exhaustedText = /A full window of earlier addresses is still unpaid/;
const newAddress = () => screen.getByRole('button', { name: /New address/ }) as HTMLButtonElement;

describe('ReceiveCard', () => {
  it('shows the address with a labelled copy button and no index', () => {
    render(<ReceiveCard walletId="w" receive={{ address: first, index: 3, gapExhausted: false }} m={2} n={3} />);
    expect(screen.getByLabelText(first)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Copy address/ })).toBeTruthy();
    expect(screen.queryByText(/address #/)).toBeNull();
  });

  it('follows a newer address from a reload', () => {
    const { rerender } = render(
      <ReceiveCard walletId="w" receive={{ address: first, index: 1, gapExhausted: false }} m={2} n={3} />,
    );
    rerender(<ReceiveCard walletId="w" receive={{ address: second, index: 2, gapExhausted: true }} m={2} n={3} />);
    expect(screen.getByLabelText(second)).toBeTruthy();
    expect(screen.getByText(exhaustedText)).toBeTruthy();
    expect(newAddress().disabled).toBe(true);
  });

  it('frees the button once a reload says addresses are available again', () => {
    const { rerender } = render(
      <ReceiveCard walletId="w" receive={{ address: first, index: 19, gapExhausted: true }} m={2} n={3} />,
    );
    expect(newAddress().disabled).toBe(true);
    rerender(<ReceiveCard walletId="w" receive={{ address: first, index: 19, gapExhausted: false }} m={2} n={3} />);
    expect(newAddress().disabled).toBe(false);
    expect(screen.queryByText(exhaustedText)).toBeNull();
  });

  it('stops offering new addresses when the backend refuses one', async () => {
    vi.mocked(freshMsigAddress).mockRejectedValueOnce({ response: { status: 409, data: 'full window' } });
    render(<ReceiveCard walletId="w" receive={{ address: first, index: 1, gapExhausted: false }} m={2} n={3} />);
    fireEvent.click(newAddress());
    expect(await screen.findByText(exhaustedText)).toBeTruthy();
    expect(newAddress().disabled).toBe(true);
  });

  it('shows a fresh address it was handed', async () => {
    vi.mocked(freshMsigAddress).mockResolvedValueOnce({ address: second, index: 2, gapExhausted: false });
    render(<ReceiveCard walletId="w" receive={{ address: first, index: 1, gapExhausted: false }} m={2} n={3} />);
    fireEvent.click(newAddress());
    await waitFor(() => expect(screen.getByLabelText(second)).toBeTruthy());
  });
});
