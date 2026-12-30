// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it } from 'vitest';
import { knownSigningDevice, separateUrParts, signingDeviceInfo, urLinesFile } from './signingDevice';

describe('signing devices', () => {
  it('takes the Passport Prime for a wallet without a stored device', () => {
    expect(signingDeviceInfo('').id).toBe('passport');
    expect(signingDeviceInfo(undefined).id).toBe('passport');
    expect(signingDeviceInfo('ledger').id).toBe('passport');
    expect(signingDeviceInfo('keystone').id).toBe('keystone');
  });

  it('knows which device exchanges files and shows a balance', () => {
    const passport = signingDeviceInfo('passport');
    const keystone = signingDeviceInfo('keystone');
    expect([passport.hasFiles, passport.hasBalance]).toEqual([true, true]);
    expect([keystone.hasFiles, keystone.hasBalance]).toEqual([false, false]);
  });

  it('names only devices it knows', () => {
    expect(knownSigningDevice('keystone')).toBe('keystone');
    expect(knownSigningDevice('passport')).toBe('passport');
    expect(knownSigningDevice('')).toBeNull();
    expect(knownSigningDevice('trezor')).toBeNull();
  });

  it('separates the parts of a series pasted as one line', () => {
    expect(separateUrParts('UR:DCR-ACCOUNTS/1-2/AAUR:DCR-ACCOUNTS/2-2/BB')).toBe('UR:DCR-ACCOUNTS/1-2/AA UR:DCR-ACCOUNTS/2-2/BB');
    expect(separateUrParts(' ur:dcr-account/aa \n')).toBe('ur:dcr-account/aa');
    expect(separateUrParts('ur:a/1-2/x\nur:a/2-2/y')).toBe('ur:a/1-2/x ur:a/2-2/y');
    expect(separateUrParts('dpubZabc')).toBe('dpubZabc');
  });

  it('writes a code as a file with one part per line', () => {
    expect(urLinesFile(['ur:dcr-sign-request/1-2/aa', 'ur:dcr-sign-request/2-2/bb'])).toBe(
      'UR:DCR-SIGN-REQUEST/1-2/AA\nUR:DCR-SIGN-REQUEST/2-2/BB\n',
    );
  });
});
