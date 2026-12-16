// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { Wifi } from 'lucide-react';
import { IconTile } from './IconTile';

afterEach(cleanup);

const parts = (tone?: Parameters<typeof IconTile>[0]['tone'], size?: 'md' | 'sm', spin?: boolean) => {
  const { container } = render(<IconTile icon={Wifi} tone={tone} size={size} spin={spin} />);
  const tile = container.firstElementChild as HTMLElement;
  const svg = tile.querySelector('svg') as SVGElement;
  return { tile: tile.className, svg };
};

describe('IconTile', () => {
  it('defaults to the medium primary tile with a decorative icon', () => {
    const { tile, svg } = parts();
    expect(tile).toContain('p-3 rounded-xl');
    expect(tile).toContain('bg-primary/10 border-primary/20 text-primary');
    expect(svg.getAttribute('class')).toContain('h-6 w-6');
    expect(svg.getAttribute('class')).not.toContain('animate-spin');
    expect(svg.getAttribute('aria-hidden')).toBe('true');
  });

  it('shrinks to the small tile', () => {
    const { tile, svg } = parts(undefined, 'sm');
    expect(tile).toContain('p-2 rounded-lg');
    expect(svg.getAttribute('class')).toContain('h-5 w-5');
  });

  it.each([
    ['muted', 'bg-muted/10 border-border/50 text-muted-foreground'],
    ['success', 'bg-success/10 border-success/20 text-success'],
    ['warning', 'bg-warning/10 border-warning/30 text-warning'],
    ['destructive', 'bg-destructive/10 border-destructive/20 text-destructive'],
  ] as const)('tints the %s tone', (tone, cls) => {
    expect(parts(tone).tile).toContain(cls);
  });

  it('spins the icon when asked', () => {
    expect(parts(undefined, undefined, true).svg.getAttribute('class')).toContain('animate-spin');
  });
});
