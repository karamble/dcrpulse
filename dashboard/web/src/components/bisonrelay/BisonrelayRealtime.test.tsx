import { StrictMode } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BisonrelayRealtime } from './BisonrelayRealtime';
import type { PipelineOptions } from './realtime/AudioPipeline';
import type { BisonrelayLiveEvent, RTDTSession } from '../../services/bisonrelayApi';
import {
  dissolveRTDTSession,
  getBisonrelayContacts,
  getBisonrelayIdentity,
  getBisonrelayRTDTMessages,
  leaveRTDTSession,
  listRTDTSessions,
} from '../../services/bisonrelayApi';
import { startRinger } from './realtime/ringer';

const state = vi.hoisted(() => ({
  instances: [] as {
    opts: PipelineOptions;
    muted: boolean;
    stop: ReturnType<typeof vi.fn>;
    setMuted: ReturnType<typeof vi.fn>;
  }[],
  listeners: new Set<(e: BisonrelayLiveEvent) => void>(),
  addListener: vi.fn(),
  stopRinger: vi.fn(),
  secure: true,
}));
vi.mock('./realtime/AudioPipeline', () => ({
  inSecureContext: () => state.secure,
  supportsWebCodecsAudio: () => true,
  RealtimeAudioPipeline: class {
    muted: boolean;
    constructor(readonly opts: PipelineOptions) {
      this.muted = opts.initialMuted ?? false;
      state.instances.push(this);
    }
    start = vi.fn(async () => { this.opts.callbacks?.onConnected?.(); });
    stop = vi.fn();
    setMuted = vi.fn((value: boolean) => { this.muted = value; });
    outboundCounters = () => ({ sent: 0, rateLimited: 0 });
    livePeerIDs = () => [];
    dropPeer = vi.fn();
    attachVideo = vi.fn();
    sendVideo = vi.fn(() => false);
  },
}));
vi.mock('./BisonrelayLiveProvider', () => ({ useBisonrelayLive: () => ({ addListener: state.addListener }) }));
vi.mock('./realtime/IncomingInviteBanner', () => ({ IncomingInviteBanner: () => null }));
vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...await original<typeof import('../../services/bisonrelayApi')>(),
  listRTDTSessions: vi.fn(),
  getBisonrelayRTDTMessages: vi.fn(),
  getBisonrelayContacts: vi.fn(),
  getBisonrelayIdentity: vi.fn(),
  dissolveRTDTSession: vi.fn(),
  leaveRTDTSession: vi.fn(),
}));
vi.mock('./realtime/ringer', () => ({
  OUTGOING_RINGBACK: 'ringback.mp3',
  INCOMING_RING: 'ring.mp3',
  startRinger: vi.fn(() => state.stopRinger),
}));
// The real limit is a minute; the caller tests only need it to pass, and the
// tests that drop a call to the waiting screen need to get it back first.
vi.mock('../../hooks/useIncomingCalls', () => ({ MISSED_AFTER_MS: 300 }));
const A = 'a'.repeat(64), B = 'b'.repeat(64);
const session = (rv: string, live = true): RTDTSession => ({
  rv, live, description: rv, size: 2, owner: 'owner', is_instant: true,
  local_peer_id: 1, is_admin: false, hot_audio: false,
  members: [{ uid: 'owner', peer_id: 1, accepted: true, publisher: true }],
  publishers: [{ uid: 'owner', peer_id: 1, alias: 'Owner' }],
});
const current = () => state.instances[state.instances.length - 1];
const emit = async (rv: string) => {
  await act(async () => {
    for (const fn of [...state.listeners]) fn({ type: 'rtdt-session-updated', payload: { sessRV: rv } });
  });
};

beforeEach(() => {
  state.instances.length = 0; state.listeners.clear(); state.secure = true;
  state.addListener.mockImplementation((fn) => { state.listeners.add(fn); return () => state.listeners.delete(fn); });
  vi.mocked(listRTDTSessions).mockReset().mockResolvedValue([session(A), session(B)]);
  vi.mocked(getBisonrelayRTDTMessages).mockReset().mockResolvedValue([]);
  vi.mocked(getBisonrelayContacts).mockReset().mockResolvedValue([]);
  vi.mocked(getBisonrelayIdentity).mockReset().mockResolvedValue({});
  vi.mocked(dissolveRTDTSession).mockReset().mockResolvedValue();
  vi.mocked(leaveRTDTSession).mockReset().mockResolvedValue();
  vi.mocked(startRinger).mockClear();
  state.stopRinger.mockReset();
  Object.defineProperty(Element.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
  window.history.replaceState({}, '', `#realtime/room/${A}`);
});
afterEach(cleanup);

describe('call mute UI lifecycle', () => {
  it('preserves mute when a live call replaces its pipeline', async () => {
    render(<StrictMode><BisonrelayRealtime /></StrictMode>);
    const button = await screen.findByRole('button', { name: 'Mic on' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(button);
    const old = current();
    expect(old.muted).toBe(true);
    expect(screen.getByRole('button', { name: 'Muted' })).toBeTruthy();
    vi.mocked(listRTDTSessions).mockResolvedValue([session(A, false)]);
    await emit(A);
    expect(old.stop).toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Muted' })).toBeNull(); // waiting screen hides call controls
    vi.mocked(listRTDTSessions).mockResolvedValue([session(A)]);
    await emit(A);
    await waitFor(() => expect(current()).not.toBe(old));
    expect(current().opts.initialMuted).toBe(true);
    expect(current().muted).toBe(true);
    expect((screen.getByRole('button', { name: 'Muted' }) as HTMLButtonElement).disabled).toBe(false);
    // Effect cleanup also revokes old callbacks, independent of the class guard.
    act(() => {
      old.opts.callbacks?.onDisconnected?.();
      old.opts.callbacks?.onError?.('stale error');
    });
    expect(screen.queryByText('stale error')).toBeNull();
    expect((screen.getByRole('button', { name: 'Muted' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('uses synchronous intent for rapid toggles before React rerenders', async () => {
    render(<BisonrelayRealtime />);
    const button = await screen.findByRole('button', { name: 'Mic on' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    act(() => { button.click(); button.click(); });
    expect(current().setMuted.mock.calls.map(([value]) => value)).toEqual([true, false]);
    expect(current().muted).toBe(false);
    expect(screen.getByRole('button', { name: 'Mic on' })).toBeTruthy();
  });

  it('resets mute for a different room and stops the old pipeline on unmount', async () => {
    const view = render(<StrictMode><BisonrelayRealtime /></StrictMode>);
    const button = await screen.findByRole('button', { name: 'Mic on' });
    await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(button);
    const old = current();
    act(() => {
      window.history.replaceState({}, '', `#realtime/room/${B}`);
      window.dispatchEvent(new HashChangeEvent('hashchange'));
    });
    await waitFor(() => expect(current().opts.rv).toBe(B));
    expect(old.stop).toHaveBeenCalled();
    expect(current().opts.initialMuted).toBe(false);
    expect(screen.getByRole('button', { name: 'Mic on' })).toBeTruthy();
    view.unmount();
    for (const p of state.instances) expect(p.stop).toHaveBeenCalled();
  });
});

// A call we placed that nobody has answered yet: we own it, nobody else has
// accepted, and Bison Relay has not joined us live.
const ringing = (rv: string): RTDTSession => ({ ...session(rv, false), is_admin: true });
const fire = async (type: string, payload: Record<string, unknown>) => {
  await act(async () => {
    for (const fn of [...state.listeners]) fn({ type, payload } as BisonrelayLiveEvent);
  });
};

describe('outgoing call', () => {
  it('plays the ringback while unanswered and hangs up by dissolving', async () => {
    vi.mocked(listRTDTSessions).mockResolvedValue([ringing(A)]);
    render(<BisonrelayRealtime />);
    const hangUp = await screen.findByRole('button', { name: 'Hang up' });
    expect(startRinger).toHaveBeenCalledWith('ringback.mp3', 3000);

    fireEvent.click(hangUp);
    await waitFor(() => expect(dissolveRTDTSession).toHaveBeenCalledWith(A));
    expect(leaveRTDTSession).not.toHaveBeenCalled();
  });

  it('shows who is being called', async () => {
    vi.mocked(getBisonrelayContacts).mockResolvedValue([{ id: { identity: 'callee', nick: 'Carol' } }]);
    const toCarol = ringing(A);
    toCarol.members.push({ uid: 'callee', peer_id: 2, accepted: false, publisher: true });
    vi.mocked(listRTDTSessions).mockResolvedValue([toCarol]);
    render(<BisonrelayRealtime />);
    await screen.findByRole('button', { name: 'Hang up' });
    expect(await screen.findByText('Carol')).toBeTruthy();
  });

  it('ends the call when nobody answers in time', async () => {
    vi.mocked(listRTDTSessions).mockResolvedValue([ringing(A)]);
    render(<BisonrelayRealtime />);
    expect(await screen.findByText('No answer')).toBeTruthy();
    expect(dissolveRTDTSession).toHaveBeenCalledWith(A);
    expect(state.stopRinger).toHaveBeenCalled();
  });

  it('says so when the other side declines', async () => {
    vi.mocked(listRTDTSessions).mockResolvedValue([ringing(A)]);
    render(<BisonrelayRealtime />);
    await screen.findByRole('button', { name: 'Hang up' });
    await fire('rtdt-invite-canceled', { sessRV: A, byNick: 'Bob' });
    expect(screen.getByText('Call declined')).toBeTruthy();
    expect(screen.getByText('Bob declined the call.')).toBeTruthy();
    expect(state.stopRinger).toHaveBeenCalled();
  });

  it('dissolves on tab close when we own the call, and only leaves otherwise', async () => {
    const beacon = vi.fn(() => true);
    Object.defineProperty(navigator, 'sendBeacon', { configurable: true, value: beacon });
    vi.mocked(listRTDTSessions).mockResolvedValue([ringing(A)]);
    render(<BisonrelayRealtime />);
    await screen.findByRole('button', { name: 'Hang up' });
    window.dispatchEvent(new Event('beforeunload'));
    expect(beacon).toHaveBeenLastCalledWith(`/api/br/rtdt/sessions/${A}/dissolve`);
    cleanup();

    const theirs = { ...session(A), owner: 'them', members: [{ uid: 'me', peer_id: 1, accepted: true, publisher: true }] };
    vi.mocked(listRTDTSessions).mockResolvedValue([theirs]);
    render(<BisonrelayRealtime />);
    await waitFor(() => expect(current()).toBeTruthy());
    window.dispatchEvent(new Event('beforeunload'));
    expect(beacon).toHaveBeenLastCalledWith(`/api/br/rtdt/sessions/${A}/leave`);
  });

  it('ends a live call we own when the other side hangs up', async () => {
    render(<BisonrelayRealtime />);
    await waitFor(() => expect(current()).toBeTruthy());
    await fire('rtdt-peer-exited', { sessRV: A, peerID: 2 });
    expect(dissolveRTDTSession).toHaveBeenCalledWith(A);
  });

  it('leaves ending a 1:1 call to its owner', async () => {
    const theirs = { ...session(A), owner: 'them', members: [{ uid: 'me', peer_id: 1, accepted: true, publisher: true }] };
    vi.mocked(listRTDTSessions).mockResolvedValue([theirs]);
    render(<BisonrelayRealtime />);
    await waitFor(() => expect(current()).toBeTruthy());
    await fire('rtdt-peer-exited', { sessRV: A, peerID: 2 });
    expect(dissolveRTDTSession).not.toHaveBeenCalled();
  });

  it('keeps a group call we own going when one participant leaves', async () => {
    vi.mocked(listRTDTSessions).mockResolvedValue([{ ...session(A), size: 3 }]);
    render(<BisonrelayRealtime />);
    await waitFor(() => expect(current()).toBeTruthy());
    await fire('rtdt-peer-exited', { sessRV: A, peerID: 2 });
    expect(dissolveRTDTSession).not.toHaveBeenCalled();
  });
});

describe('video in a call', () => {
  it('gives a live call its video side on the media socket', async () => {
    render(<BisonrelayRealtime />);
    await waitFor(() => expect(current()).toBeTruthy());
    await waitFor(() => expect((current() as unknown as { attachVideo: ReturnType<typeof vi.fn> }).attachVideo).toHaveBeenCalledWith(expect.any(Function)));
  });
});

describe('opened over plain HTTP', () => {
  it('shows the HTTPS ways for the address in use instead of the calls', () => {
    state.secure = false;
    render(<BisonrelayRealtime />);
    const { host, hostname, port } = window.location;
    expect(screen.getByText('Calls need a secure connection')).toBeTruthy();
    expect(screen.getByRole('link', { name: `Open https://${host}` }).getAttribute('href'))
      .toBe(`https://${host}/#realtime/room/${A}`);
    const local = `127.0.0.1:${port || '80'}`;
    expect(screen.getByText(`tailscale serve --bg --https=8443 http://${local}`)).toBeTruthy();
    expect(screen.getByText(`ssh -L 8135:${local} user@${hostname}`)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Step-by-step guide' })).toBeTruthy();
    expect(state.instances).toHaveLength(0);
  });
});
