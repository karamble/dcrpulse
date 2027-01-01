// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RTDTSession } from '../../../services/bisonrelayApi';
import {
  createRTDTSession,
  getBisonrelayContacts,
  getBisonrelayIdentity,
  inviteToRTDTSession,
  joinRTDTSession,
  listRTDTSessions,
} from '../../../services/bisonrelayApi';
import { NewRoomModal } from './NewRoomModal';
import { RoomList } from './RoomList';

vi.mock('../BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => undefined }),
}));
vi.mock('../../../services/bisonrelayApi', async (original) => ({
  ...await original<typeof import('../../../services/bisonrelayApi')>(),
  listRTDTSessions: vi.fn(),
  joinRTDTSession: vi.fn(),
  getBisonrelayContacts: vi.fn(),
  getBisonrelayIdentity: vi.fn(),
  createRTDTSession: vi.fn(),
  inviteToRTDTSession: vi.fn(),
}));

const ME = 'me-uid', BOB = 'bob-uid', ANN = 'ann-uid';
const rv = (c: string) => c.repeat(64);

// session builds one session as we see it, as peer 1 with the given owner.
const session = (id: string, over: Partial<RTDTSession> & { owner: string }): RTDTSession => ({
  rv: rv(id), live: false, description: '', size: 4, is_instant: false, local_peer_id: 1,
  is_admin: false, hot_audio: false,
  members: [{ uid: ME, peer_id: 1, accepted: true, publisher: true }],
  publishers: [{ uid: over.owner, peer_id: over.owner === ME ? 1 : 2, alias: '' }],
  ...over,
});

const liveCallWithBob = session('a', {
  owner: ME, is_instant: true, live: true, size: 2,
  members: [
    { uid: ME, peer_id: 1, accepted: true, publisher: true },
    { uid: BOB, peer_id: 2, accepted: true, publisher: true },
  ],
});
const ownRoom = session('b', { owner: ME, description: 'Weekly sync' });
const annsRoom = session('c', { owner: ANN, description: 'Book club' });
const annsUnkeyedRoom = session('d', { owner: ANN, description: 'Not ready', publishers: [] });

beforeEach(() => {
  vi.mocked(listRTDTSessions).mockReset();
  vi.mocked(joinRTDTSession).mockReset().mockResolvedValue();
  vi.mocked(getBisonrelayContacts).mockReset().mockResolvedValue([
    { id: { identity: BOB, nick: 'Bob' } },
    { id: { identity: ANN, nick: 'Ann' } },
  ]);
  vi.mocked(getBisonrelayIdentity).mockReset().mockResolvedValue({ identity: ME, nick: 'me' });
});
afterEach(cleanup);

const section = (title: string) => screen.getByRole('heading', { name: new RegExp(`^${title}`) }).parentElement!;

describe('room list', () => {
  it('groups sessions by what they are to us and names people instead of ids', async () => {
    vi.mocked(listRTDTSessions).mockResolvedValue([ownRoom, liveCallWithBob, annsRoom]);
    render(<RoomList onOpen={vi.fn()} />);

    const active = await waitFor(() => section('Active calls'));
    expect(await within(active).findByText('Call with Bob')).toBeTruthy();
    expect(within(section('Your rooms')).getByText('Weekly sync')).toBeTruthy();
    const joined = section('Joined rooms');
    expect(within(joined).getByText('Book club')).toBeTruthy();
    expect(await within(joined).findByText(/^Hosted by Ann/)).toBeTruthy();
    expect(screen.queryByRole('heading', { name: /^Instant calls/ })).toBeNull();
    expect(screen.queryByText(new RegExp(rv('a').slice(0, 16)))).toBeNull();
  });

  it('counts a room the same for its owner and its guests', async () => {
    const pubs = [ME, BOB, ANN].map((uid, i) => ({ uid, peer_id: i + 1, alias: '' }));
    const live = [2, 3].map((peer_id) => ({ peer_id, has_sound_stream: false, has_sound: false }));
    const invited = { uid: 'carl-uid', peer_id: 4, accepted: false, publisher: true };
    const members = [...pubs.map((p) => ({ uid: p.uid, peer_id: p.peer_id, accepted: true, publisher: true })), invited];
    vi.mocked(listRTDTSessions).mockResolvedValue([
      session('e', { owner: ME, description: 'Mine', live: true, live_peers: live, publishers: pubs, members }),
      session('f', { owner: ANN, description: 'Guest', live: true, live_peers: live, publishers: pubs, members: [] }),
      session('1', { owner: ANN, description: 'Idle', publishers: pubs, members: [] }),
    ]);
    render(<RoomList onOpen={vi.fn()} />);
    expect(await screen.findByText('Your room · 3 of 4 in the call · 1 invited')).toBeTruthy();
    expect(await screen.findByText('Hosted by Ann · 3 of 4 in the call')).toBeTruthy();
    expect(screen.getByText('Hosted by Ann · 3 of 4 seats taken')).toBeTruthy();
  });

  it('opens a live call and joins an idle room only once its owner\'s keys are in', async () => {
    const onOpen = vi.fn();
    vi.mocked(listRTDTSessions).mockResolvedValue([liveCallWithBob, annsRoom, annsUnkeyedRoom]);
    render(<RoomList onOpen={onOpen} />);

    fireEvent.click(await screen.findByRole('button', { name: 'Open' }));
    expect(onOpen).toHaveBeenLastCalledWith(rv('a'));

    const waiting = screen.getByRole('button', { name: 'Waiting…' }) as HTMLButtonElement;
    expect(waiting.disabled).toBe(true);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Join' })); });
    expect(joinRTDTSession).toHaveBeenCalledWith(rv('c'));
    expect(onOpen).toHaveBeenLastCalledWith(rv('c'));
  });

  it('turns into an empty state that still offers both ways to start', async () => {
    vi.mocked(listRTDTSessions).mockResolvedValue([]);
    render(<RoomList onOpen={vi.fn()} />);
    expect(await screen.findByText('No calls yet')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Start a call' }));
    expect(screen.getByRole('heading', { name: 'Start a call' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    fireEvent.click(screen.getByRole('button', { name: 'New room' }));
    expect(screen.getByRole('heading', { name: 'New group room' })).toBeTruthy();
  });
});

describe('new room dialog', () => {
  it('keeps the seats between 2 and 32 and invites the picked contacts', async () => {
    vi.mocked(createRTDTSession).mockReset().mockResolvedValue({ rv: rv('e') } as RTDTSession);
    vi.mocked(inviteToRTDTSession).mockReset().mockResolvedValue();
    const onJoined = vi.fn();
    render(<NewRoomModal onClose={vi.fn()} onJoined={onJoined} />);

    const seats = screen.getByLabelText('Seats, you included') as HTMLInputElement;
    for (let i = 0; i < 5; i++) fireEvent.click(screen.getByRole('button', { name: 'Fewer seats' }));
    expect(seats.value).toBe('2');
    expect((screen.getByRole('button', { name: 'Fewer seats' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(seats, { target: { value: '31' } });
    fireEvent.click(screen.getByRole('button', { name: 'More seats' }));
    fireEvent.click(screen.getByRole('button', { name: 'More seats' }));
    expect(seats.value).toBe('32');

    const bob = await screen.findByRole('checkbox', { name: 'Bob' });
    fireEvent.click(bob);
    expect(bob.getAttribute('aria-checked')).toBe('true');
    fireEvent.change(screen.getByLabelText('Name (optional)'), { target: { value: ' Standup ' } });
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Create and join' })); });

    expect(createRTDTSession).toHaveBeenCalledWith(32, 'Standup');
    expect(inviteToRTDTSession).toHaveBeenCalledWith(rv('e'), [BOB], true);
    expect(joinRTDTSession).toHaveBeenCalledWith(rv('e'));
    expect(onJoined).toHaveBeenCalledWith(rv('e'));
  });
});
