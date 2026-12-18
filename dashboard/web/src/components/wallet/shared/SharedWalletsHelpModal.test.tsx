import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { SharedWalletsHelpModal } from './SharedWalletsHelpModal';
import { formatDuration } from '../../../utils/date';

afterEach(cleanup);

const section = (title: string) =>
  within(screen.getByRole('heading', { name: title }).parentElement as HTMLElement);

describe('SharedWalletsHelpModal', () => {
  it('walks through the sections in order, reseed last', () => {
    render(<SharedWalletsHelpModal onClose={() => {}} />);
    const headings = screen.getAllByRole('heading', { level: 3 }).map((h) => h.textContent);
    expect(headings).toEqual([
      'What a shared wallet is',
      'How it works',
      'The 16 words',
      'Restoring after a reseed',
    ]);
  });

  it('lists the five setup steps and how a payment goes', () => {
    render(<SharedWalletsHelpModal onClose={() => {}} />);
    const how = section('How it works');
    expect(how.getAllByRole('listitem')).toHaveLength(5);
    expect(how.getByText('Every cosigner compares the 16-word fingerprint and confirms.')).toBeTruthy();
    expect(how.getByText(/A payment request expires if it does not collect enough signatures in time\./)).toBeTruthy();
  });

  it('names the request lifetime when the block time is known', () => {
    render(<SharedWalletsHelpModal onClose={() => {}} expiry={{ blocks: 288, blockSeconds: 300 }} />);
    expect(
      section('How it works').getByText(new RegExp(`A payment request expires about ${formatDuration(288 * 300)} after it is created\\.`)),
    ).toBeTruthy();
  });

  it('says the 16 words are not a seed', () => {
    render(<SharedWalletsHelpModal onClose={() => {}} />);
    expect(section('The 16 words').getByText(/They are not a seed\./)).toBeTruthy();
  });
});
