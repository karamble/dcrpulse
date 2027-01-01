// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, createEvent, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CornerWindow } from './CornerWindow';

const rect = (left: number, top: number, width: number, height: number) =>
  ({ left, top, width, height, right: left + width, bottom: top + height }) as DOMRect;

// jsdom knows no pointer events, so their fields are set by hand.
const pointer = (type: 'pointerDown' | 'pointerMove' | 'pointerUp' | 'pointerCancel', el: Element, x: number, y: number, id = 1) => {
  const e = createEvent[type](el);
  Object.defineProperties(e, {
    pointerId: { value: id }, isPrimary: { value: id === 1 }, clientX: { value: x }, clientY: { value: y },
  });
  fireEvent(el, e);
};

const box = () => screen.getByRole('group', { name: 'Corner window' });
const swapButton = () => screen.getByRole('button', { name: 'Swap pictures' });

// place puts the window at x, y on a stage of 400 x 2000 seen through an 800 high screen.
const place = (x: number, y: number) => {
  vi.spyOn(box().parentElement!, 'getBoundingClientRect').mockReturnValue(rect(0, 0, 400, 2000));
  vi.spyOn(box(), 'getBoundingClientRect').mockReturnValue(rect(x, y, 100, 130));
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('innerHeight', 800);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('CornerWindow', () => {
  it('starts bottom right and moves to the corner it was dropped nearest to', () => {
    render(<CornerWindow speaking={false}>me</CornerWindow>);
    expect(box().className).toMatch(/mt-auto.*self-end/);
    const drop = (x: number, y: number) => {
      place(x, y);
      pointer('pointerDown', box(), 300, 500);
      pointer('pointerMove', box(), 250, 400);
      expect(box().style.transform).toBe('translate(-50px, -100px)');
      pointer('pointerUp', box(), 250, 400);
      expect(box().style.transform).toBe('');
    };
    drop(20, 100);
    expect(box().className).toMatch(/mb-auto.*self-start/);
    // Below the middle of the screen, though still high on the long stage.
    drop(280, 500);
    expect(box().className).toMatch(/mt-auto.*self-end/);
    drop(20, 500);
    expect(box().className).toMatch(/mt-auto.*self-start/);
  });

  it('takes a small movement for a tap, and no click from a drag', () => {
    const onSwap = vi.fn();
    render(<CornerWindow speaking={false} onSwap={onSwap}>me</CornerWindow>);
    pointer('pointerDown', swapButton(), 300, 500);
    pointer('pointerMove', swapButton(), 304, 503);
    expect(box().style.transform).toBe('');
    pointer('pointerUp', swapButton(), 304, 503);
    fireEvent.click(swapButton());
    expect(onSwap).toHaveBeenCalledTimes(1);

    pointer('pointerDown', swapButton(), 300, 500);
    pointer('pointerMove', swapButton(), 200, 300);
    pointer('pointerUp', swapButton(), 200, 300);
    fireEvent.click(swapButton());
    expect(onSwap).toHaveBeenCalledTimes(1);

    // The next click, from a keyboard for example, counts again.
    act(() => vi.advanceTimersByTime(1));
    fireEvent.click(swapButton());
    expect(onSwap).toHaveBeenCalledTimes(2);
  });

  it('stays in its corner when the drag is taken away or a second finger moves', () => {
    render(<CornerWindow speaking={false}>me</CornerWindow>);
    place(20, 100);
    pointer('pointerDown', box(), 300, 500);
    pointer('pointerDown', box(), 10, 10, 2);
    pointer('pointerMove', box(), 100, 100, 2);
    expect(box().style.transform).toBe('');
    pointer('pointerMove', box(), 250, 400);
    pointer('pointerCancel', box(), 250, 400);
    expect(box().style.transform).toBe('');
    expect(box().className).toMatch(/mt-auto.*self-end/);
  });

  it('has nothing to tap without a swap', () => {
    render(<CornerWindow speaking>me</CornerWindow>);
    expect(screen.queryByRole('button')).toBeNull();
    expect(box().className).toContain('ring-success');
  });
});
