// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, render, screen } from '@testing-library/react';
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

  it('draws nothing without parts', () => {
    const { container } = render(<AnimatedQr parts={[]} />);
    expect(container.querySelector('svg')).toBeNull();
  });
});
