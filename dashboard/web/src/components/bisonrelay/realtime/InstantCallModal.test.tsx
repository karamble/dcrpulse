// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RTDTSession } from '../../../services/bisonrelayApi';
import { createInstantRTDTSession, getBisonrelayContacts } from '../../../services/bisonrelayApi';
import { takeStartWithCamera } from './callIntent';
import { InstantCallModal } from './InstantCallModal';

vi.mock('../../../services/bisonrelayApi', async (original) => ({
  ...await original<typeof import('../../../services/bisonrelayApi')>(),
  getBisonrelayContacts: vi.fn(),
  createInstantRTDTSession: vi.fn(),
}));

const ALICE = 'a1'.repeat(32);

const placeCall = async (button: string, rv: string) => {
  vi.mocked(createInstantRTDTSession).mockResolvedValue({ rv } as RTDTSession);
  // What the call view would read the moment it opens.
  let startWithCamera: boolean | null = null;
  const onJoined = vi.fn((joined: string) => { startWithCamera = takeStartWithCamera(joined); });
  render(<InstantCallModal onClose={vi.fn()} onJoined={onJoined} />);
  fireEvent.click(await screen.findByRole('button', { name: button }));
  await waitFor(() => expect(onJoined).toHaveBeenCalledWith(rv));
  expect(createInstantRTDTSession).toHaveBeenCalledWith([ALICE]);
  return startWithCamera;
};

beforeEach(() => {
  vi.mocked(getBisonrelayContacts).mockReset().mockResolvedValue([{ id: { identity: ALICE, nick: 'alice' } }]);
  vi.mocked(createInstantRTDTSession).mockReset();
});
afterEach(cleanup);

describe('instant call', () => {
  it('starts an audio call with the camera off', async () => {
    expect(await placeCall('Audio call with alice', 'd'.repeat(64))).toBe(false);
  });

  it('starts a video call with the camera asked for before the call view opens', async () => {
    expect(await placeCall('Video call with alice', 'e'.repeat(64))).toBe(true);
  });
});
