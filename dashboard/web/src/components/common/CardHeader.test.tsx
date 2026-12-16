// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { Wifi } from 'lucide-react';
import { CardHeader } from './CardHeader';

afterEach(cleanup);

describe('CardHeader', () => {
  it('renders a card header: h3 title, subtitle, medium tile and actions at the side', () => {
    const { container } = render(
      <CardHeader
        icon={Wifi}
        title="Connected Peers"
        subtitle="Active network connections"
        actions={<button>Refresh</button>}
        className="mb-6"
      />,
    );
    const heading = screen.getByRole('heading', { level: 3, name: 'Connected Peers' });
    expect(heading.className).toBe('text-lg font-semibold');
    expect(screen.getByText('Active network connections').className).toBe('text-sm text-muted-foreground');
    expect(container.querySelector('svg')?.parentElement?.className).toContain('p-3 rounded-xl');
    const button = screen.getByRole('button', { name: 'Refresh' });
    expect(heading.parentElement?.contains(button)).toBe(false);
    expect(heading.parentElement?.parentElement?.contains(button)).toBe(false);
    expect((container.firstElementChild as HTMLElement).className).toContain('justify-between gap-3 mb-6');
  });

  it('renders a section header: h2 title and small tile, no subtitle or actions when not given', () => {
    const { container } = render(<CardHeader icon={Wifi} title="Send" variant="section" />);
    const heading = screen.getByRole('heading', { level: 2, name: 'Send' });
    expect(heading.className).toBe('text-xl font-semibold');
    expect(heading.nextElementSibling).toBeNull();
    expect(container.querySelector('svg')?.parentElement?.className).toContain('p-2 rounded-lg');
    const wrapper = container.firstElementChild as HTMLElement;
    expect(wrapper.children).toHaveLength(1);
  });

  it('takes a heading level, tone and spin', () => {
    const { container } = render(
      <CardHeader icon={Wifi} title="Dashboard locked" as="h1" tone="destructive" spin />,
    );
    expect(screen.getByRole('heading', { level: 1, name: 'Dashboard locked' })).toBeTruthy();
    const svg = container.querySelector('svg') as SVGElement;
    expect(svg.parentElement?.className).toContain('text-destructive');
    expect(svg.getAttribute('class')).toContain('animate-spin');
  });
});
