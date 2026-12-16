import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { TicketPoolInfo } from './TicketPoolInfo';

afterEach(cleanup);

const card = (spv: boolean) =>
  render(
    <TicketPoolInfo poolSize={41000} currentDifficulty={203.5} estimatedMin={190} estimatedMax={220} estimatedExpected={205} allMempoolTix={3} spv={spv} />,
  );

describe('TicketPoolInfo', () => {
  it('shows only the ticket price over SPV', () => {
    card(true);
    expect(screen.getByText('203.50 DCR')).toBeTruthy();
    expect(screen.getByText(/need the full node/)).toBeTruthy();
    expect(screen.queryByText('Pool Size')).toBeNull();
  });

  it('shows the whole pool on a full node', () => {
    card(false);
    expect(screen.getByText('Pool Size')).toBeTruthy();
    expect(screen.queryByText(/need the full node/)).toBeNull();
  });
});
