// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ShieldCheck } from 'lucide-react';
import { Alert } from './Alert';

afterEach(cleanup);

const box = (text: string) => screen.getByText(text).closest('div.flex') as HTMLElement;
const iconOf = (el: HTMLElement) => el.querySelector('svg');

describe('Alert', () => {
  it('announces an error with its tone and default icon', () => {
    render(<Alert tone="error">Send failed</Alert>);
    const el = screen.getByRole('alert');
    expect(el.textContent).toBe('Send failed');
    expect(el.className).toContain('bg-destructive/10');
    expect(el.className).toContain('border-destructive/30');
    expect(screen.getByText('Send failed').className).toContain('text-destructive');
    expect(iconOf(el)?.getAttribute('class')).toContain('lucide-circle-alert');
  });

  it('gives the other tones no role, their colours and readable body text', () => {
    render(
      <>
        <Alert tone="warning">careful</Alert>
        <Alert tone="info">note</Alert>
        <Alert tone="success">done</Alert>
      </>,
    );
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByRole('status')).toBeNull();
    expect(box('careful').className).toContain('bg-warning/10');
    expect(box('note').className).toContain('bg-primary/10');
    expect(box('done').className).toContain('bg-success/10');
    for (const t of ['careful', 'note', 'done']) {
      expect(screen.getByText(t).className).toContain('text-foreground/80');
    }
    expect(iconOf(box('careful'))?.getAttribute('class')).toContain('lucide-triangle-alert');
    expect(iconOf(box('note'))?.getAttribute('class')).toContain('lucide-info');
    expect(iconOf(box('done'))?.getAttribute('class')).toContain('lucide-circle-check');
  });

  it('renders a bold title in the tone colour above the message', () => {
    render(<Alert tone="warning" title="Important">Write your seed down.</Alert>);
    const title = screen.getByText('Important');
    expect(title.tagName).toBe('P');
    expect(title.className).toContain('font-semibold');
    expect(title.className).toContain('text-warning');
  });

  it('takes a custom icon or none', () => {
    render(
      <>
        <Alert tone="success" icon={ShieldCheck}>verified</Alert>
        <Alert tone="error" icon={null}>bare</Alert>
      </>,
    );
    expect(iconOf(box('verified'))?.getAttribute('class')).toContain('lucide-shield-check');
    expect(iconOf(screen.getByRole('alert'))).toBeNull();
  });

  it('renders an action that works', () => {
    const onRetry = vi.fn();
    render(
      <Alert tone="error" action={<button onClick={onRetry}>Retry</button>}>
        Offline
      </Alert>,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('maps sizes to padding, radius and text size', () => {
    render(
      <>
        <Alert tone="warning" size="sm">small</Alert>
        <Alert tone="warning">medium</Alert>
        <Alert tone="warning" size="lg">large</Alert>
      </>,
    );
    expect(box('small').className).toContain('p-2.5');
    expect(box('small').className).toContain('text-xs');
    expect(iconOf(box('small'))?.getAttribute('class')).toContain('h-3.5');
    expect(box('medium').className).toContain('p-3');
    expect(box('medium').className).toContain('rounded-lg');
    expect(box('large').className).toContain('p-4');
    expect(box('large').className).toContain('rounded-xl');
  });

  it('lets a role override the default and appends className', () => {
    render(
      <Alert tone="success" role="status" className="mt-2 break-all">
        Backup verified
      </Alert>,
    );
    const el = screen.getByRole('status');
    expect(el.className).toContain('mt-2 break-all');
  });
});
