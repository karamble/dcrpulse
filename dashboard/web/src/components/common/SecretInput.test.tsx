// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { createRef } from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { SecretInput } from './SecretInput';
import { secretFieldProps } from '../../utils/secretField';

afterEach(cleanup);

const expectSecretAttrs = (el: HTMLElement) => {
  expect(el.getAttribute('autocomplete')).toBe('off');
  expect(el.getAttribute('spellcheck')).toBe('false');
  expect(el.getAttribute('autocorrect')).toBe('off');
  expect(el.getAttribute('autocapitalize')).toBe('off');
  for (const attr of ['data-lpignore', 'data-1p-ignore', 'data-bwignore']) {
    expect(el.getAttribute(attr)).toBe(secretFieldProps[attr as keyof typeof secretFieldProps]);
  }
};

it('is a password field with every secret attribute', () => {
  render(<SecretInput aria-label="pass" />);
  const el = screen.getByLabelText('pass');
  expect(el.getAttribute('type')).toBe('password');
  expectSecretAttrs(el);
});

it('shows the text when revealed and keeps the attributes', () => {
  render(<SecretInput aria-label="pass" revealed />);
  const el = screen.getByLabelText('pass');
  expect(el.getAttribute('type')).toBe('text');
  expectSecretAttrs(el);
});

it('passes id, value, onChange, disabled and the ref through', () => {
  const onChange = vi.fn();
  const ref = createRef<HTMLInputElement>();
  render(<SecretInput ref={ref} id="pw" aria-label="pass" value="abc" onChange={onChange} disabled />);
  const el = screen.getByLabelText('pass') as HTMLInputElement;
  expect(el.id).toBe('pw');
  expect(el.value).toBe('abc');
  expect(el.disabled).toBe(true);
  expect(ref.current).toBe(el);
  fireEvent.change(el, { target: { value: 'abcd' } });
  expect(onChange).toHaveBeenCalledTimes(1);
});

it('keeps the secret attributes even if a caller sneaks a hint in', () => {
  const sneaky = { autoComplete: 'current-password' } as unknown as Record<string, never>;
  render(<SecretInput aria-label="pass" {...sneaky} />);
  expect(screen.getByLabelText('pass').getAttribute('autocomplete')).toBe('off');
});
