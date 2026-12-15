// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { PassphraseModal } from '../components/wallet/PassphraseModal';

afterEach(cleanup);

const sources = import.meta.glob(['../**/*.tsx', '!../**/*.test.tsx'], {
  query: '?raw', import: 'default', eager: true,
}) as Record<string, string>;

const SECRET_INPUT = '../components/common/SecretInput.tsx';
const ELEMENT = /<(input|textarea)\b(?:[^<>]|=>|\{[^{}]*\})*?\/?>/gs;
// A literal password type, or a type expression with no string literal at all
// (e.g. type={type}), which could hide one.
const isPassword = (el: string) =>
  /type=("password"|\{[^}]*'password'[^}]*\})/.test(el) || /type=\{[^}'"]*\}/.test(el);
const HINTS = /autoComplete=|spellCheck=|autoCorrect=|autoCapitalize=/;

// checkSources returns the files with a raw password field outside SecretInput
// and the number of SecretInput uses.
const checkSources = (files: Record<string, string>) => {
  const raw: string[] = [];
  let uses = 0;
  for (const [file, src] of Object.entries(files)) {
    uses += (src.match(/<SecretInput\b/g) ?? []).length;
    if (file === SECRET_INPUT) continue;
    for (const [el] of src.matchAll(ELEMENT)) {
      if (isPassword(el)) raw.push(file);
    }
  }
  return { raw, uses };
};

describe('secret fields', () => {
  it('every password field is a SecretInput', () => {
    const { raw, uses } = checkSources(sources);
    expect(raw).toEqual([]);
    expect(uses).toBeGreaterThanOrEqual(34);
  });

  it('catches a raw password input added anywhere else', () => {
    const { raw } = checkSources({ '../x/New.tsx': '<input id="p" type="password" value={v} />' });
    expect(raw).toEqual(['../x/New.tsx']);
    expect(checkSources({ '../x/T.tsx': "<input type={show ? 'text' : 'password'} />" }).raw).toHaveLength(1);
    expect(checkSources({ '../x/V.tsx': '<input type={type} value={v} />' }).raw).toHaveLength(1);
    expect(checkSources({ '../x/D.tsx': "<input type={isDate ? 'date' : 'text'} />" }).raw).toEqual([]);
  });

  it('SecretInput spreads secretFieldProps last and sets no hint of its own', () => {
    const src = sources[SECRET_INPUT];
    const input = src.match(ELEMENT)?.[0] ?? '';
    expect(input.trimEnd().endsWith('{...secretFieldProps} />')).toBe(true);
    expect(HINTS.test(input)).toBe(false);
  });

  it('no source asks the browser to store a password', () => {
    const hits = Object.entries(sources)
      .filter(([, src]) => /current-password|new-password/.test(src))
      .map(([file]) => file);
    expect(hits).toEqual([]);
  });

  it('renders a passphrase field no browser or extension may fill, save or spellcheck', () => {
    render(<PassphraseModal isOpen title="Unlock" submitLabel="Unlock" onSubmit={async () => {}} onClose={() => {}} />);
    const input = document.getElementById('passphrase-modal-input')!;
    expect(input.getAttribute('type')).toBe('password');
    expect(input.getAttribute('autocomplete')).toBe('off');
    expect(input.getAttribute('spellcheck')).toBe('false');
    expect(input.getAttribute('autocorrect')).toBe('off');
    expect(input.getAttribute('autocapitalize')).toBe('off');
    for (const attr of ['data-lpignore', 'data-1p-ignore', 'data-bwignore']) {
      expect(input.getAttribute(attr)).toBe('true');
    }
  });
});
