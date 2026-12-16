import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ConsensusTab } from './ConsensusTab';
import { getAgendas, getAgendaVotes, type ConsensusVoteInfo } from '../../services/api';

vi.mock('../../services/api', () => ({ getAgendas: vi.fn(), getAgendaVotes: vi.fn(), setAgendaChoice: vi.fn() }));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

const spvInfo: ConsensusVoteInfo = {
  currentVoteVersion: 11, voteInProgress: false, quorum: 0, totalVotes: 0, currentHeight: 0,
  windowStartHeight: 0, windowEndHeight: 0, progressUnavailable: true,
  agendas: [{
    id: 'maxtreasuryspend', description: 'Change the treasury spend limit', status: '', voteVersion: 11,
    voteStartHeight: 0, voteEndHeight: 0, startTime: 0, expireTime: 0, since: 0, quorumProgress: 0,
    currentChoice: 'yes',
    choices: [
      { id: 'abstain', description: 'abstain voting for change', isAbstain: true, isNo: false, count: 0, progress: 0 },
      { id: 'no', description: 'keep the existing limit', isAbstain: false, isNo: true, count: 0, progress: 0 },
      { id: 'yes', description: 'change the limit', isAbstain: false, isNo: false, count: 0, progress: 0 },
    ],
  }],
} as unknown as ConsensusVoteInfo;

describe('ConsensusTab over SPV', () => {
  it('lists the agendas with your choice and no progress', async () => {
    vi.mocked(getAgendas).mockResolvedValue(spvInfo);
    render(<ConsensusTab />);
    expect(await screen.findByText(/Vote status and progress need the full node/)).toBeTruthy();
    expect(screen.getByText('maxtreasuryspend')).toBeTruthy();
    expect(screen.getByText('current choice')).toBeTruthy();
    expect(screen.queryByText(/No rule change is being voted on/)).toBeNull();
  });

  it('still lets you pick a choice', async () => {
    vi.mocked(getAgendas).mockResolvedValue(spvInfo);
    render(<ConsensusTab />);
    const no = (await screen.findByText('keep the existing limit')).closest('button') as HTMLButtonElement;
    expect(no.disabled).toBe(false);
    expect(getAgendaVotes).not.toHaveBeenCalled();
  });
});
