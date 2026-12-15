// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { Spinner } from './Spinner';

afterEach(cleanup);

it('spins at the given size and hides from screen readers without a label', () => {
  const { container } = render(<Spinner className="h-12 w-12" />);
  const svg = container.querySelector('svg') as SVGElement;
  expect(svg.getAttribute('class')).toContain('h-12 w-12');
  expect(svg.getAttribute('class')).toContain('animate-spin');
  expect(svg.getAttribute('aria-hidden')).toBe('true');
  expect(svg.getAttribute('role')).toBeNull();
});

it('announces itself when labelled', () => {
  render(<Spinner label="Loading blocks" />);
  const el = screen.getByRole('status', { name: 'Loading blocks' });
  expect(el.getAttribute('aria-hidden')).toBeNull();
  expect(el.getAttribute('class')).toContain('h-8 w-8');
});
