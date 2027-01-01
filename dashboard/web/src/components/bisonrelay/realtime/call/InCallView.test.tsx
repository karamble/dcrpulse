// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RTDTSession } from '../../../../services/bisonrelayApi';
import { getBisonrelayRTDTMessages } from '../../../../services/bisonrelayApi';
import { createFakeVideoCall, type VideoCall } from '../videoCall';
import { InCallView, type InCallViewProps } from './InCallView';

vi.mock('../../BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => undefined }),
}));
vi.mock('../../../../services/bisonrelayApi', async (original) => ({
  ...await original<typeof import('../../../../services/bisonrelayApi')>(),
  getBisonrelayRTDTMessages: vi.fn(),
}));

const RV = 'c'.repeat(64);
const NAMES: Record<number, string> = { 2: 'Bob', 3: 'Carol', 4: 'Dave' };
const nameOf = (id: number) => NAMES[id] ?? `Guest ${id}`;

// sessionWith is a live room we are in as peer 1, with the given remote peers.
const sessionWith = (peers: number[]): RTDTSession => ({
  rv: RV, live: true, description: 'standup', size: 16, owner: 'me', is_instant: false,
  local_peer_id: 1, is_admin: false, hot_audio: false,
  members: [1, ...peers].map((id) => ({ uid: `uid-${id}`, peer_id: id, accepted: true, publisher: true })),
  publishers: [1, ...peers].map((id) => ({ uid: `uid-${id}`, peer_id: id, alias: id === 1 ? 'Me' : nameOf(id) })),
});

const props = (video: VideoCall | null, peers: number[]): InCallViewProps => {
  const session = sessionWith(peers);
  return {
    rv: RV, session, connected: true, reconnecting: null, err: null, sendErr: null,
    onDismissSendErr: vi.fn(), muted: false, onToggleMute: vi.fn(), video,
    livePeerIDs: peers, speakingMap: {}, bufferDepthMap: {}, peerGains: {}, departed: {}, gone: [],
    directory: { lookup: () => undefined, me: null },
    peerLabel: (id) => session.publishers.find((p) => p.peer_id === id)?.alias ?? `peer ${id}`,
    onPeerGainChange: vi.fn(), onKickPeer: vi.fn(), busyAdmin: null,
    onInvite: vi.fn(), onRotateCookies: vi.fn(), onDissolve: vi.fn(), onLeave: vi.fn(),
    stats: {
      packetsSent: 0, packetsInbound: 0, livePeers: peers.length, allowanceRefreshes: 0,
      allowanceAddedBytes: 0, lastRefreshAt: null, rttMs: null, paidMatoms: 0,
    },
  };
};

const stage = () => screen.getByRole('list', { name: 'Call stage' });
const order = () => within(stage()).getAllByRole('listitem').map((li) => li.getAttribute('aria-label'));
const videoTiles = () => within(stage()).queryAllByRole('img', { name: /^Video from / });

// screenIs answers the phone query; without it the tests run as a computer.
const screenIs = (phone: boolean) =>
  vi.stubGlobal('matchMedia', (q: string) => ({
    matches: phone && q.includes('pointer: coarse'),
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));

beforeEach(() => {
  vi.mocked(getBisonrelayRTDTMessages).mockReset().mockResolvedValue([]);
  Object.defineProperty(Element.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('call stage', () => {
  it('moves participants with video to the front and back among the avatars when it stops', () => {
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, [2, 3, 4])} />);
    expect(order()).toEqual(['You', 'Bob', 'Carol', 'Dave']);
    expect(videoTiles()).toHaveLength(0);

    act(() => fake.setVideoPeers([4]));
    expect(order()).toEqual(['Dave', 'You', 'Bob', 'Carol']);
    expect(within(stage()).getByRole('img', { name: 'Video from Dave' })).toBeTruthy();

    act(() => fake.setVideoPeers([3]));
    expect(order()).toEqual(['Carol', 'You', 'Bob', 'Dave']);
    expect(within(stage()).queryByRole('img', { name: 'Video from Dave' })).toBeNull();

    // Our own camera puts us among the video tiles too.
    act(() => fake.setCameraState('on'));
    expect(order()).toEqual(['You', 'Carol', 'Bob', 'Dave']);
    expect(within(stage()).getByLabelText('Your camera')).toBeTruthy();

    act(() => fake.setVideoPeers([]));
    act(() => fake.setCameraState('off'));
    expect(order()).toEqual(['You', 'Bob', 'Carol', 'Dave']);
    expect(videoTiles()).toHaveLength(0);
  });

  it('gives at most nine participants a video tile and badges the rest', () => {
    const peers = Array.from({ length: 12 }, (_, i) => i + 2);
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, peers)} />);
    act(() => fake.setVideoPeers(peers));

    expect(videoTiles().map((el) => el.getAttribute('aria-label'))).toEqual(
      peers.slice(0, 9).map((id) => `Video from ${nameOf(id)}`),
    );
    const items = within(stage()).getAllByRole('listitem');
    expect(items).toHaveLength(13);
    // The three past the cap come next, small and badged; we follow without video.
    expect(items.slice(9, 12).map((li) => li.getAttribute('aria-label'))).toEqual(['Guest 11', 'Guest 12', 'Guest 13']);
    for (const li of items.slice(9, 12)) expect(within(li).getByText('Video')).toBeTruthy();
    expect(within(stage()).getAllByText('Video')).toHaveLength(3);
    expect(items[12].getAttribute('aria-label')).toBe('You');
  });

  it('switches a participant\'s video off and on here, from the tile and from the panel', () => {
    const fake = createFakeVideoCall();
    const setPeerVisible = vi.spyOn(fake.call, 'setPeerVisible');
    render(<InCallView {...props(fake.call, [2, 3])} />);
    act(() => fake.setVideoPeers([2]));
    expect(order()).toEqual(['Bob', 'You', 'Carol']);

    fireEvent.click(within(stage()).getByRole('button', { name: 'Hide video from Bob' }));
    expect(setPeerVisible).toHaveBeenLastCalledWith(2, false);
    expect(fake.isVisible(2)).toBe(false);
    expect(within(stage()).queryByRole('img', { name: 'Video from Bob' })).toBeNull();
    expect(order()).toEqual(['You', 'Bob', 'Carol']);

    fireEvent.click(within(stage()).getByRole('button', { name: 'Show video from Bob' }));
    expect(setPeerVisible).toHaveBeenLastCalledWith(2, true);
    expect(fake.isVisible(2)).toBe(true);
    expect(within(stage()).getByRole('img', { name: 'Video from Bob' })).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Participants' }));
    const list = screen.getByRole('list', { name: 'Participants list' });
    fireEvent.click(within(list).getByRole('button', { name: 'Hide video from Bob' }));
    expect(fake.isVisible(2)).toBe(false);
    expect(within(stage()).queryByRole('img', { name: 'Video from Bob' })).toBeNull();
    fireEvent.click(within(list).getByRole('button', { name: 'Show video from Bob' }));
    expect(fake.isVisible(2)).toBe(true);
  });
});

describe('camera button', () => {
  it('turns the camera on and off and says why it could not start', async () => {
    const fake = createFakeVideoCall();
    const setCamera = vi.spyOn(fake.call, 'setCamera');
    render(<InCallView {...props(fake.call, [2])} />);

    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Camera off' })); });
    expect(setCamera).toHaveBeenLastCalledWith(true);
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Camera on' })); });
    expect(setCamera).toHaveBeenLastCalledWith(false);
    expect(screen.getByRole('button', { name: 'Camera off' })).toBeTruthy();

    act(() => fake.setCameraState('starting'));
    expect((screen.getByRole('button', { name: 'Starting camera' }) as HTMLButtonElement).disabled).toBe(true);

    act(() => fake.setCameraState('denied', 'NotAllowedError'));
    expect(screen.getByText(/^Camera blocked\. Allow camera access/)).toBeTruthy();
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Camera blocked' })); });
    expect(setCamera).toHaveBeenLastCalledWith(true);

    act(() => fake.setCameraState('error', 'Could not start video source'));
    expect(screen.getByRole('button', { name: 'Camera failed' })).toBeTruthy();
    expect(screen.getByText('Camera failed: Could not start video source.')).toBeTruthy();
  });

  it('is shown but disabled while the call has no video', () => {
    render(<InCallView {...props(null, [2])} />);
    expect((screen.getByRole('button', { name: 'Camera off' }) as HTMLButtonElement).disabled).toBe(true);
    expect(within(stage()).queryAllByRole('button', { name: /video from/ })).toHaveLength(0);
  });
});

describe('corner window on a phone', () => {
  const corner = () => screen.queryByRole('group', { name: 'Corner window' });
  const tile = (name: string) => within(stage()).getByRole('listitem', { name }).firstElementChild!;

  it('holds our picture while someone else is on video, and swaps with theirs', () => {
    screenIs(true);
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, [2])} />);
    act(() => fake.setCameraState('on'));
    expect(corner()).toBeNull();
    expect(order()).toEqual(['You', 'Bob']);

    act(() => fake.setVideoPeers([2]));
    act(() => fake.setCameras({ canFlip: true }));
    expect(order()).toEqual(['Bob']);
    expect(tile('Bob').className).toContain('aspect-[3/4]');
    expect(within(corner()!).getByLabelText('Your camera')).toBeTruthy();
    expect(within(corner()!).getByRole('button', { name: 'Switch camera' })).toBeTruthy();

    const swap = () => fireEvent.click(within(corner()!).getByRole('button', { name: 'Swap pictures' }));
    swap();
    expect(order()).toEqual(['You']);
    expect(within(corner()!).getByRole('img', { name: 'Video from Bob' })).toBeTruthy();
    swap();
    expect(order()).toEqual(['Bob']);

    // Their video stops while swapped: everyone is back in the list, and when
    // it returns they are the large picture again.
    swap();
    act(() => fake.setVideoPeers([]));
    expect(corner()).toBeNull();
    expect(order()).toEqual(['You', 'Bob']);
    act(() => fake.setVideoPeers([2]));
    expect(order()).toEqual(['Bob']);
  });

  it('keeps the others in the list in a group call, without a swap', () => {
    screenIs(true);
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, [2, 3, 4])} />);
    act(() => fake.setVideoPeers([2, 3]));
    expect(corner()).toBeNull();
    act(() => fake.setCameraState('on'));
    expect(order()).toEqual(['Bob', 'Carol', 'Dave']);
    expect(tile('Bob').className).toContain('aspect-[4/3]');
    expect(within(corner()!).getByLabelText('Your camera')).toBeTruthy();
    expect(within(corner()!).queryByRole('button', { name: 'Swap pictures' })).toBeNull();
  });

  it('is not there on a computer', () => {
    screenIs(false);
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, [2])} />);
    act(() => fake.setCameraState('on'));
    act(() => fake.setVideoPeers([2]));
    expect(corner()).toBeNull();
    expect(order()).toEqual(['You', 'Bob']);
    expect(tile('Bob').className).toContain('aspect-video');
  });
});

describe('front and back camera', () => {
  const flip = () => screen.queryByRole('button', { name: 'Switch camera' }) as HTMLButtonElement | null;

  it('can be switched on a phone with two cameras, and only the front one is mirrored', async () => {
    screenIs(true);
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, [2])} />);
    act(() => fake.setCameraState('on'));
    expect(flip()).toBeNull();
    act(() => fake.setCameras({ canFlip: true }));
    expect(screen.getByLabelText('Your camera').className).toContain('-scale-x-100');

    await act(async () => { fireEvent.click(flip()!); });
    expect(fake.call.getState().facing).toBe('environment');
    expect(screen.getByLabelText('Your camera').className).not.toContain('-scale-x-100');

    act(() => fake.setCameras({ flipping: true }));
    expect(flip()!.disabled).toBe(true);
  });

  it('offers no switch on a computer with two webcams', () => {
    screenIs(false);
    const fake = createFakeVideoCall();
    render(<InCallView {...props(fake.call, [2])} />);
    act(() => fake.setCameraState('on'));
    act(() => fake.setCameras({ canFlip: true }));
    expect(screen.getByLabelText('Your camera')).toBeTruthy();
    expect(flip()).toBeNull();
  });
});

describe('InCallView connection badge', () => {
  it.each([
    [{ connected: true, reconnecting: null }, 'Connected', 'text-success'],
    [{ connected: false, reconnecting: { attempt: 2 } }, 'Reconnecting (try 2)…', 'text-destructive'],
    [{ connected: false, reconnecting: null }, 'Connecting…', 'text-warning'],
  ] as const)('names the state %#', (state, label, tone) => {
    render(<InCallView {...props(null, [2])} {...(state as Partial<InCallViewProps>)} />);
    const badge = screen.getByRole('status');
    expect(badge.textContent).toBe(label);
    expect(badge.className).toContain(tone);
  });
});
