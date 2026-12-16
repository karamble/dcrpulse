// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render as rtlRender, screen } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { IncomingCallView } from '../../../hooks/useIncomingCalls';
import { IncomingCallPill } from './IncomingCallPill';
import { IncomingInviteBanner } from './IncomingInviteBanner';
import { callTime } from './callTime';

// Where the router ended up, for the tests that check a jump into the call.
const Where = () => {
  const loc = useLocation();
  return <span data-testid="where">{`${loc.pathname}${loc.hash}`}</span>;
};
const render = (ui: ReactElement, at = '/wallet') =>
  rtlRender(
    <MemoryRouter initialEntries={[at]}>
      <Routes>
        <Route
          path="*"
          element={
            <>
              {ui}
              <Where />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  );

const state = vi.hoisted(() => ({
  calls: [] as IncomingCallView[],
  accept: vi.fn(),
  decline: vi.fn(),
  callBack: vi.fn(),
}));
vi.mock('./IncomingCallsProvider', () => ({
  useIncomingCalls: () => ({
    calls: state.calls,
    accept: state.accept,
    decline: state.decline,
    callBack: state.callBack,
    busyRV: null,
    error: null,
  }),
}));

const call = (rv: string, over: Partial<IncomingCallView> = {}): IncomingCallView => ({
  sessRV: rv,
  inviter: `u-${rv}`,
  inviterNick: `nick-${rv}`,
  size: 2,
  description: '',
  asPublisher: true,
  isInstant: true,
  receivedMs: Date.now(),
  missed: false,
  ...over,
});

beforeEach(() => {
  state.calls = [];
  state.accept.mockReset().mockResolvedValue(false);
  state.decline.mockReset().mockResolvedValue(true);
  state.callBack.mockReset().mockResolvedValue(null);
});
afterEach(cleanup);

describe('IncomingCallPill', () => {
  it('offers a ringing call with the time it came in, and declines it', () => {
    const c = call('aa');
    state.calls = [c];
    render(<IncomingCallPill />);
    expect(screen.getByText('Incoming call')).toBeTruthy();
    expect(screen.getByText(`Received at ${callTime(c.receivedMs)}`)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Answer' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
    expect(state.decline).toHaveBeenCalledWith(c);
  });

  it('keeps a missed call with call back and dismiss instead of answer', () => {
    const c = call('aa', { missed: true });
    state.calls = [c];
    render(<IncomingCallPill />);
    expect(screen.getByText('Missed call')).toBeTruthy();
    expect(screen.getByText(`Called at ${callTime(c.receivedMs)}`)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Answer' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Call back' }));
    expect(state.callBack).toHaveBeenCalledWith(c);
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(state.decline).toHaveBeenCalledWith(c);
  });

  it('shows a ringing call ahead of an older missed one', () => {
    state.calls = [call('aa', { missed: true }), call('bb'), call('cc', { missed: true })];
    render(<IncomingCallPill />);
    expect(screen.getByText('nick-bb')).toBeTruthy();
    expect(screen.getByText('+2 waiting')).toBeTruthy();
  });
});

describe('IncomingInviteBanner', () => {
  it('declines a ringing call and calls back a missed one', () => {
    const ringing = call('aa');
    const missed = call('bb', { missed: true });
    state.calls = [ringing, missed];
    render(<IncomingInviteBanner activeRV={null} onAccepted={() => undefined} />);
    expect(screen.getByText('Incoming call from nick-aa')).toBeTruthy();
    expect(screen.getByText('Missed call from nick-bb')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Decline' }));
    expect(state.decline).toHaveBeenCalledWith(ringing);
    fireEvent.click(screen.getByRole('button', { name: 'Call back' }));
    expect(state.callBack).toHaveBeenCalledWith(missed);
  });

  it("shows the caller's avatar on both cards", () => {
    // The first bytes of a PNG, so the avatar renders as an image.
    state.calls = [call('aa', { avatarB64: 'iVBORw0KGgo=' })];
    const { container } = render(<IncomingCallPill />);
    expect(container.querySelector('img')?.getAttribute('src')).toBe('data:image/png;base64,iVBORw0KGgo=');
    cleanup();
    const banner = render(<IncomingInviteBanner activeRV={null} onAccepted={() => undefined} />);
    expect(banner.container.querySelector('img')?.getAttribute('src')).toBe('data:image/png;base64,iVBORw0KGgo=');
  });

  it('takes the user straight into an answered call from another page', async () => {
    const c = call('aa');
    state.calls = [c];
    state.accept.mockResolvedValue(true);
    render(<IncomingCallPill />, '/wallet');
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    });
    expect(screen.getByTestId('where').textContent).toBe('/br#realtime/room/aa');
  });

  it('only switches the room on the Bison Relay page itself', async () => {
    const c = call('bb');
    state.calls = [c];
    state.accept.mockResolvedValue(true);
    render(<IncomingCallPill />, '/br');
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Answer' }));
    });
    expect(window.location.hash).toBe('#realtime/room/bb');
    expect(screen.getByTestId('where').textContent).toBe('/br');
  });
});
