// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QrScanner } from './QrScanner';
import { checkUrProgress, scanQrFrame } from '../../services/api';

vi.mock('../../services/api', () => ({ scanQrFrame: vi.fn(), checkUrProgress: vi.fn() }));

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
  vi.mocked(checkUrProgress).mockReset().mockResolvedValue({ fraction: 0.3, complete: false });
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
  it('says that scanning needs HTTPS where the page is not a secure context', () => {
    openCamera(false);
    render(<QrScanner onResult={() => {}} />);
    expect(screen.getByText('Camera scanning needs HTTPS or localhost. Use the file instead.')).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it('says so where the browser gives no camera access', () => {
    Object.defineProperty(window, 'isSecureContext', { configurable: true, value: true });
    Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: undefined });
    render(<QrScanner onResult={() => {}} />);
    expect(screen.getByText('This browser gives no camera access. Use the file instead.')).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
    expect(getUserMedia).not.toHaveBeenCalled();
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

  it('keeps scanning a series until the node says its frames suffice', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));

    // The stream is past its plain parts: every frame is numbered above them.
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/445-2/MIXA');
    await round();
    expect(checkUrProgress).toHaveBeenLastCalledWith(['UR:DCR-SIGNED-TX/445-2/MIXA']);
    expect(screen.getByText(/Reading the animated code: 30%/)).toBeTruthy();

    // No code in view, then the frame again: nothing new to ask about.
    vi.mocked(scanQrFrame).mockResolvedValue('');
    await round();
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/445-2/MIXA');
    await round();
    expect(checkUrProgress).toHaveBeenCalledTimes(1);
    expect(onResult).not.toHaveBeenCalled();
    expect(stop).not.toHaveBeenCalled();

    vi.mocked(checkUrProgress).mockResolvedValue({ fraction: 1, complete: true });
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/9-2/MIXB');
    await round();
    expect(checkUrProgress).toHaveBeenLastCalledWith(['UR:DCR-SIGNED-TX/9-2/MIXB', 'UR:DCR-SIGNED-TX/445-2/MIXA']);
    expect(onResult).toHaveBeenCalledWith('UR:DCR-SIGNED-TX/9-2/MIXB UR:DCR-SIGNED-TX/445-2/MIXA');
    expect(stop).toHaveBeenCalled();
  });

  it('does not ask the node about a code that is complete on its own', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNATURE/CCCC');
    await round();
    expect(onResult).toHaveBeenCalledWith('UR:DCR-SIGNATURE/CCCC');
    expect(checkUrProgress).not.toHaveBeenCalled();
  });

  it('starts over when the node refuses the frames', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));

    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/4-2/AAAA');
    await round();
    expect(screen.getByText(/Reading the animated code: 30%/)).toBeTruthy();
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/5-2/BADA');
    vi.mocked(checkUrProgress).mockRejectedValue({ response: { status: 400 } });
    await round();
    expect(screen.queryByText(/Reading the animated code/)).toBeNull();

    vi.mocked(checkUrProgress).mockResolvedValue({ fraction: 1, complete: true });
    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/6-2/GOOD');
    await round();
    expect(checkUrProgress).toHaveBeenLastCalledWith(['UR:DCR-SIGNED-TX/6-2/GOOD']);
    expect(onResult).toHaveBeenCalledWith('UR:DCR-SIGNED-TX/6-2/GOOD');
  });

  it('asks again with the same frames when the node could not be reached', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));

    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/5-2/AAAA');
    vi.mocked(checkUrProgress).mockRejectedValue(new Error('network'));
    await round();
    expect(onResult).not.toHaveBeenCalled();

    // The same frame stays in view; the question is put again and answered.
    vi.mocked(checkUrProgress).mockResolvedValue({ fraction: 1, complete: true });
    await round();
    expect(checkUrProgress).toHaveBeenCalledTimes(2);
    expect(onResult).toHaveBeenCalledWith('UR:DCR-SIGNED-TX/5-2/AAAA');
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

  it('shows the state of the camera before a code is read', async () => {
    openCamera();
    render(<QrScanner onResult={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    expect(screen.getByRole('status').textContent).toBe('Opening the camera…');
    await round();
    expect(screen.getByRole('status').textContent).toBe('Hold the QR code of the device in front of the camera');
  });

  it('says so when frames keep failing and takes it back on the next good one', async () => {
    openCamera();
    render(<QrScanner onResult={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    vi.mocked(scanQrFrame).mockRejectedValue(new Error('network'));
    for (let i = 0; i < 7; i++) await round();
    expect(screen.queryByText(/frames cannot be read right now/)).toBeNull();
    await round();
    expect(screen.getByText(/frames cannot be read right now/)).toBeTruthy();

    vi.mocked(scanQrFrame).mockResolvedValue('');
    await round();
    expect(screen.queryByText(/frames cannot be read right now/)).toBeNull();
  });

  it('names a QR code of another kind and does not return it', async () => {
    openCamera();
    const onResult = vi.fn();
    render(<QrScanner onResult={onResult} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    vi.mocked(scanQrFrame).mockResolvedValue('dpubZF4LSCdF7y8x8CX1mGz4DEKHGTy9Jd5jMmhJPfTqPqTc');
    await round();
    expect(screen.getByText(/not one the dashboard reads/)).toBeTruthy();
    expect(onResult).not.toHaveBeenCalled();

    vi.mocked(scanQrFrame).mockResolvedValue('UR:DCR-SIGNED-TX/1-2/AAAA');
    await round();
    expect(screen.queryByText(/not one the dashboard reads/)).toBeNull();
  });

  it('names a missing camera and opens it again on request', async () => {
    openCamera();
    getUserMedia.mockRejectedValue(Object.assign(new Error('no device'), { name: 'NotFoundError' }));
    render(<QrScanner onResult={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    await round();
    expect(screen.getByRole('alert').textContent).toMatch(/No camera was found/);
    expect(getUserMedia).toHaveBeenCalledTimes(1);

    getUserMedia.mockResolvedValue({ getTracks: () => [{ stop }] });
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(getUserMedia).toHaveBeenCalledTimes(2);
    await round();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(scanQrFrame).toHaveBeenCalled();
  });

  it('stops on Escape without passing the key on', async () => {
    openCamera();
    render(<QrScanner onResult={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    await round();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Stop scanning' }));

    const passedOn = fireEvent.keyDown(screen.getByRole('group', { name: 'Camera scanner' }), { key: 'Escape' });
    expect(passedOn).toBe(false);
    expect(stop).toHaveBeenCalled();
    const trigger = screen.getByRole('button', { name: 'Scan with the camera' });
    expect(document.activeElement).toBe(trigger);
  });
});
