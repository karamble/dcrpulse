import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TreasuryPaymentsCard } from './TreasuryPaymentsCard';
import { DialogProvider } from '../common/DialogProvider';

vi.mock('../../services/treasuryStorage', () => ({
  getAllTSpends: () => [],
  getTreasuryStats: () => ({ totalSpentAtoms: 0, count: 0, paymentsSyncHeight: 1141000, flowsSyncHeight: 1118350 }),
  exportTreasuryData: () => '{}',
  importTreasuryData: () => ({ success: true }),
  clearTreasuryData: () => {},
}));

afterEach(cleanup);

describe('treasury payments refresh', () => {
  it('starts the payments refresh, and holds it while a scan runs', () => {
    const onRefresh = vi.fn();
    const card = (props: Partial<Parameters<typeof TreasuryPaymentsCard>[0]>) => (
      <DialogProvider>
        <TreasuryPaymentsCard onRefresh={onRefresh} {...props} />
      </DialogProvider>
    );
    const { rerender } = render(card({}));
    const button = () => screen.getByRole('button', { name: 'Refresh' });
    expect(screen.getByText(/Synced through block 1,141,000/)).toBeTruthy();
    fireEvent.click(button());
    expect(onRefresh).toHaveBeenCalledTimes(1);

    const progress = {
      isScanning: true, kind: 'payments' as const, phase: 'payments' as const, fromHeight: 1141001, currentHeight: 1141344,
      totalHeight: 1141654, progress: 50, tspendFound: 0, taddFound: 0, message: 'Reading the treasury vote blocks for payments',
    };
    rerender(card({ scan: { kind: 'payments', progress } }));
    expect(button().hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('Reading the treasury vote blocks for payments')).toBeTruthy();

    rerender(card({ scan: { kind: 'flows', progress: null } }));
    expect(button().hasAttribute('disabled')).toBe(true);
    expect(screen.queryByRole('status')).toBeNull();

    rerender(card({ note: { kind: 'payments', text: 'Stopped at a block that could not be read', warn: true } }));
    expect(button().hasAttribute('disabled')).toBe(false);
    expect(screen.getByText('Stopped at a block that could not be read').className).toContain('text-yellow-500');
  });
});
