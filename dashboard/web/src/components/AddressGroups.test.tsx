import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { AddressGroups } from './AddressGroups';

afterEach(cleanup);

const address = 'DsaUbXVq4MyddM64HAW86gGuKGm8JMt2D2p';

const groupsOf = (container: HTMLElement) => {
  const line = container.querySelector('[aria-hidden="true"]') as HTMLElement;
  return { line, groups: Array.from(line.children).map((g) => g.textContent ?? '') };
};

describe('AddressGroups', () => {
  it('keeps the address on one line by default', () => {
    const { container } = render(<AddressGroups value={address} />);
    const { line } = groupsOf(container);
    expect(line.className).toContain('whitespace-nowrap');
    expect(line.className).not.toContain('flex-wrap');
  });

  it('wraps only between whole groups when asked to', () => {
    const { container } = render(<AddressGroups value={address} wrap />);
    const { line, groups } = groupsOf(container);
    expect(line.className).toContain('flex-wrap');
    expect(line.className).not.toContain('whitespace-nowrap');
    expect(groups.join('')).toBe(address);
    expect(groups.slice(0, -1).every((g) => g.length === 5)).toBe(true);
    expect(screen.getByLabelText(address)).toBeTruthy();
  });

  it('shows a short value as it is', () => {
    render(<AddressGroups value="Dsshort" wrap />);
    expect(screen.getByText('Dsshort')).toBeTruthy();
  });
});
