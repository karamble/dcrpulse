// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AnimatedQr } from './AnimatedQr';

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const drawn = (container: HTMLElement) => container.querySelector('svg')?.innerHTML;

describe('AnimatedQr', () => {
  it('cycles through the parts of a series and starts over', () => {
    const { container } = render(<AnimatedQr parts={['ur:x/1-3/aaaa', 'ur:x/2-3/bbbb', 'ur:x/3-3/cccc']} caption="scan" />);
    const first = drawn(container);
    expect(screen.getByText(/part 1 of 3/)).toBeTruthy();

    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(screen.getByText(/part 2 of 3/)).toBeTruthy();
    expect(drawn(container)).not.toEqual(first);

    act(() => {
      vi.advanceTimersByTime(800);
    });
    expect(screen.getByText(/part 1 of 3/)).toBeTruthy();
    expect(drawn(container)).toEqual(first);
  });

  it('shows a single code without a part counter and never changes it', () => {
    const { container } = render(<AnimatedQr parts={['ur:x/aaaa']} caption="scan" />);
    const first = drawn(container);
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    expect(screen.queryByText(/part/)).toBeNull();
    expect(drawn(container)).toEqual(first);
  });

  it('holds one part while paused, steps on request and cycles again after Resume', () => {
    const { container } = render(<AnimatedQr parts={['ur:x/1-3/aaaa', 'ur:x/2-3/bbbb', 'ur:x/3-3/cccc']} caption="scan" />);
    const first = drawn(container);
    expect(screen.queryByRole('button', { name: 'Next part' })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Pause' }));
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    expect(screen.getByText(/part 1 of 3/)).toBeTruthy();
    expect(drawn(container)).toEqual(first);

    fireEvent.click(screen.getByRole('button', { name: 'Next part' }));
    expect(screen.getByText(/part 2 of 3/)).toBeTruthy();
    expect(drawn(container)).not.toEqual(first);
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    expect(screen.getByText(/part 2 of 3/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Resume' }));
    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(screen.getByText(/part 3 of 3/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Next part' })).toBeNull();
  });

  it('shows the code enlarged in a dialog until it is closed', () => {
    render(<AnimatedQr parts={['ur:x/1-2/aaaa', 'ur:x/2-2/bbbb']} caption="scan" />);
    expect(screen.queryByRole('dialog')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Enlarge' }));
    const dialog = screen.getByRole('dialog');
    const large = () => dialog.querySelector('svg')?.innerHTML;
    const before = large();
    expect(before).toBeTruthy();
    expect(document.querySelectorAll('svg[role="img"]')).toHaveLength(2);
    expect(dialog.textContent).toContain('part 1 of 2');

    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(dialog.textContent).toContain('part 2 of 2');
    expect(large()).not.toEqual(before);

    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.querySelectorAll('svg[role="img"]')).toHaveLength(1);
  });

  it('offers Enlarge for a single code, without Pause or a counter', () => {
    render(<AnimatedQr parts={['ur:x/aaaa']} />);
    expect(screen.getByRole('button', { name: 'Enlarge' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Pause' })).toBeNull();
    expect(screen.queryByText(/part \d+ of/)).toBeNull();
    expect(screen.getByRole('img', { name: 'QR code for the device' })).toBeTruthy();
  });

  it('draws nothing without parts', () => {
    const { container } = render(<AnimatedQr parts={[]} />);
    expect(container.querySelector('svg')).toBeNull();
  });
});
