// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SigningDeviceDialog } from './SigningDeviceChoice';

afterEach(cleanup);

const radios = () => (screen.getAllByRole('radio') as HTMLInputElement[]).map((r) => [r.value, r.checked]);

describe('SigningDeviceDialog', () => {
  it('names the detected device, selects it and returns it', () => {
    const onConfirm = vi.fn();
    render(<SigningDeviceDialog detected="keystone" initial={null} onConfirm={onConfirm} onClose={() => {}} />);
    expect(screen.getByRole('heading').textContent).toBe('Keystone 3 Pro detected');
    expect(screen.getAllByText('Detected')).toHaveLength(1);
    expect(radios()).toEqual([['passport', false], ['keystone', true]]);
    fireEvent.click(screen.getByRole('button', { name: 'Use this device' }));
    expect(onConfirm).toHaveBeenCalledWith('keystone');
  });

  it('returns the other device when the user picks it', () => {
    const onConfirm = vi.fn();
    render(<SigningDeviceDialog detected="keystone" initial={null} onConfirm={onConfirm} onClose={() => {}} />);
    fireEvent.click(screen.getByRole('radio', { name: /Passport Prime/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Use this device' }));
    expect(onConfirm).toHaveBeenCalledWith('passport');
  });

  it('selects nothing for an export that names no device and waits for a choice', () => {
    const onConfirm = vi.fn();
    render(<SigningDeviceDialog detected={null} initial={null} onConfirm={onConfirm} onClose={() => {}} />);
    expect(screen.getByRole('heading').textContent).toBe('Which device signs for this wallet?');
    expect(screen.queryByText('Detected')).toBeNull();
    expect(radios()).toEqual([['passport', false], ['keystone', false]]);
    const confirm = screen.getByRole('button', { name: 'Use this device' }) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    fireEvent.click(confirm);
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it('shows an error and stays closed to input while saving', () => {
    const onClose = vi.fn();
    render(
      <SigningDeviceDialog detected={null} initial="passport" busy error="not a watch-only wallet" onConfirm={() => {}} onClose={onClose} />,
    );
    expect(screen.getByText('not a watch-only wallet')).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Saving...' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onClose).not.toHaveBeenCalled();
  });
});
