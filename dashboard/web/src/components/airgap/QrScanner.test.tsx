// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QrScanner } from './QrScanner';
import { scanQrFrame } from '../../services/api';

vi.mock('../../services/api', () => ({ scanQrFrame: vi.fn() }));

const stop = vi.fn();
const getUserMedia = vi.fn();

const openCamera = (secure = true) => {
  Object.defineProperty(window, 'isSecureContext', { configurable: true, value: secure });
  Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: { getUserMedia } });
};

// One scan round: the timer fires, the frame is grabbed, sent and answered.
const round = async () => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(250);
  });
};

beforeEach(() => {
  vi.useFakeTimers();
  stop.mockReset();
  getUserMedia.mockReset().mockResolvedValue({ getTracks: () => [{ stop }] });
  vi.mocked(scanQrFrame).mockReset().mockResolvedValue('');
  Object.defineProperty(HTMLVideoElement.prototype, 'videoWidth', { configurable: true, get: () => 640 });
  Object.defineProperty(HTMLVideoElement.prototype, 'videoHeight', { configurable: true, get: () => 480 });
  HTMLVideoElement.prototype.play = vi.fn().mockResolvedValue(undefined);
  HTMLCanvasElement.prototype.getContext = vi.fn().mockReturnValue({ drawImage: vi.fn() }) as never;
  HTMLCanvasElement.prototype.toBlob = function (cb: BlobCallback) {
    cb({ arrayBuffer: async () => new Uint8Array([1, 2, 3]).buffer } as Blob);
  };
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe('QrScanner', () => {
  it('renders nothing where the page may not open the camera', () => {
    openCamera(false);
    const { container } = render(<QrScanner onResult={() => {}} />);
    expect(container.innerHTML).toBe('');
  });

  it('opens the camera only on request and returns a single code', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    expect(getUserMedia).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    expect(getUserMedia).toHaveBeenCalledWith(expect.objectContaining({ audio: false }));
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-ACCOUNT/ABCD');
    await round();

    expect(scanQrFrame).toHaveBeenCalledWith('AQID');
    expect(onResult).toHaveBeenCalledWith('UR:DCR-ACCOUNT/ABCD');
    expect(stop).toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Scan with the camera' })).toBeTruthy();
  });

  it('keeps scanning until every part of a series was seen', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));

    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/2-2/BBBB');
    await round();
    expect(screen.getByText(/Read 1 of 2 parts/)).toBeTruthy();
    vi.mocked(scanQrFrame).mockResolvedValue('');
    await round();
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/3-2/MIXED');
    await round();
    expect(onResult).not.toHaveBeenCalled();
    expect(stop).not.toHaveBeenCalled();

    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/1-2/AAAA');
    await round();
    expect(onResult).toHaveBeenCalledWith('UR:DCR-SIGNED-TX/1-2/AAAA UR:DCR-SIGNED-TX/2-2/BBBB');
    expect(stop).toHaveBeenCalled();
  });

  it('carries on after a frame the server refused', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    vi.mocked(scanQrFrame).mockRejectedValue(new Error('rate limit exceeded'));
    await round();
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNATURE/CCCC');
    await round();
    expect(onResult).toHaveBeenCalledWith('UR:DCR-SIGNATURE/CCCC');
  });

  it('releases the camera when scanning is stopped', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    await round();
    const sent = vi.mocked(scanQrFrame).mock.calls.length;
    expect(sent).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole('button', { name: 'Stop scanning' }));
    expect(stop).toHaveBeenCalled();
    await round();
    await round();
    expect(vi.mocked(scanQrFrame).mock.calls.length).toBe(sent);
    expect(onResult).not.toHaveBeenCalled();
  });

  it('says so when the camera cannot be opened', async () => {
    openCamera();
    getUserMedia.mockRejectedValue(new Error('NotAllowedError'));
    render(<QrScanner onResult={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    await round();
    expect(screen.getByText(/camera could not be opened/)).toBeTruthy();
    expect(scanQrFrame).not.toHaveBeenCalled();
  });
});
