// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { StatusBadge, type StatusBadgeSize, type StatusBadgeTone } from './StatusBadge';

afterEach(cleanup);

const badge = (tone: StatusBadgeTone, size?: StatusBadgeSize, title?: string) => {
  render(
    <StatusBadge tone={tone} size={size} title={title}>
      Active
    </StatusBadge>,
  );
  return screen.getByText('Active');
};

describe('StatusBadge', () => {
  it('is a small rounded pill that never wraps', () => {
    const cls = badge('muted').className;
    expect(cls).toContain('rounded-full border font-semibold whitespace-nowrap');
    expect(cls).toContain('px-2 py-0.5 text-xs');
  });

  it('shrinks to the extra small size', () => {
    expect(badge('muted', 'xs').className).toContain('px-1.5 py-0.5 text-[10px]');
  });

  it.each([
    ['success', 'bg-success/10 text-success border-success/20'],
    ['warning', 'bg-warning/10 text-warning border-warning/30'],
    ['destructive', 'bg-destructive/10 text-destructive border-destructive/20'],
    ['muted', 'bg-muted/30 text-muted-foreground border-border/50'],
    ['primary', 'bg-primary/10 text-primary border-primary/20'],
  ] as const)('tints the %s tone', (tone, cls) => {
    expect(badge(tone).className).toContain(cls);
  });

  it('explains itself on hover when given a title', () => {
    expect(badge('warning', 'xs', 'Reserved by a pending payment').getAttribute('title')).toBe(
      'Reserved by a pending payment',
    );
  });
});
