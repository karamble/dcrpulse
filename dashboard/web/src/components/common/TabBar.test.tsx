// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MessageSquare } from 'lucide-react';
import { TabBar } from './TabBar';

afterEach(cleanup);

describe('TabBar', () => {
  it('renders route tabs as links, marking only the active one current', () => {
    render(
      <MemoryRouter>
        <TabBar
          active="tickets"
          tabs={[
            { key: 'tickets', label: 'Tickets', to: 'tickets', accessKey: 't', title: 'Tickets (t)' },
            { key: 'purchase', label: 'Purchase', to: 'purchase' },
          ]}
        />
      </MemoryRouter>,
    );
    const tickets = screen.getByRole('link', { name: 'Tickets' });
    const purchase = screen.getByRole('link', { name: 'Purchase' });
    expect(tickets.getAttribute('aria-current')).toBe('page');
    expect(purchase.getAttribute('aria-current')).toBeNull();
    expect(tickets.className).toContain('border-primary text-primary font-semibold');
    expect(purchase.className).toContain('border-transparent text-muted-foreground');
    expect(tickets.getAttribute('accesskey')).toBe('t');
    expect(tickets.getAttribute('title')).toBe('Tickets (t)');
    expect(screen.queryByRole('tablist')).toBeNull();
  });

  it('renders state tabs as tabs that select by key', () => {
    const onSelect = vi.fn();
    render(
      <TabBar
        active="chat"
        onSelect={onSelect}
        size="section"
        tabs={[
          { key: 'chat', label: 'Chat', icon: MessageSquare, accessKey: 'c', title: 'Chat (access key c)' },
          { key: 'feed', label: 'Feed' },
        ]}
        trailing={<button>bell</button>}
      />,
    );
    expect(screen.getByRole('tablist')).toBeTruthy();
    const chat = screen.getByRole('tab', { name: 'Chat' });
    const feed = screen.getByRole('tab', { name: 'Feed' });
    expect(chat.getAttribute('aria-selected')).toBe('true');
    expect(feed.getAttribute('aria-selected')).toBe('false');
    expect(chat.getAttribute('accesskey')).toBe('c');
    expect(chat.getAttribute('title')).toBe('Chat (access key c)');
    expect(chat.querySelector('svg')).not.toBeNull();
    expect(chat.className).toContain('text-sm');
    fireEvent.click(feed);
    expect(onSelect).toHaveBeenCalledWith('feed');
    const bell = screen.getByRole('button', { name: 'bell' });
    expect(screen.getByRole('tablist').contains(bell)).toBe(false);
  });

  it('bleeds to the screen edge on mobile only when asked', () => {
    const tabs = [{ key: 'a', label: 'A' }];
    const { container, rerender } = render(<TabBar active="a" tabs={tabs} trailing={<span>t</span>} />);
    const nav = container.querySelector('nav') as HTMLElement;
    expect(nav.className).not.toContain('-mx-3');
    expect(screen.getByRole('tablist').className).not.toContain('px-3');
    rerender(<TabBar active="a" tabs={tabs} trailing={<span>t</span>} bleed />);
    expect(nav.className).toContain('-mx-3 sm:mx-0');
    expect(screen.getByRole('tablist').className).toContain('px-3 sm:px-0');
    expect(screen.getByText('t').parentElement?.className).toContain('pr-3 sm:pr-0');
  });

  it('maps sizes to their padding', () => {
    const tabs = [{ key: 'a', label: 'A' }];
    const { rerender } = render(<TabBar active="a" tabs={tabs} />);
    expect(screen.getByRole('tab').className).toContain('px-4 py-2');
    expect(screen.getByRole('tab').className).not.toContain('text-sm');
    rerender(<TabBar active="a" tabs={tabs} size="inline" />);
    expect(screen.getByRole('tab').className).toContain('px-3 py-1.5 text-sm');
  });
});
