// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// The air-gapped devices a watch-only wallet can sign with.
export type SigningDevice = 'passport' | 'keystone';

export interface SigningDeviceInfo {
  id: SigningDevice;
  name: string;
  maker: string;
  logo: string;
  // hasFiles: the device also exchanges files, besides QR codes.
  hasFiles: boolean;
  // hasBalance: the device shows a balance sent to it.
  hasBalance: boolean;
  // pairingHint says where the device shows its pairing code.
  pairingHint: string;
  // pairingCode is the start of the text of its pairing code.
  pairingCode: string;
}

export const SIGNING_DEVICES: SigningDeviceInfo[] = [
  {
    id: 'passport',
    name: 'Passport Prime',
    maker: 'Foundation',
    logo: '/images/foundation.svg',
    hasFiles: true,
    hasBalance: true,
    pairingHint:
      'Open the Decred app and choose "Pair Koban". It shows a QR code and can save the same data with "Save .dcracct to Airlock".',
    pairingCode: 'UR:DCR-ACCOUNT',
  },
  {
    id: 'keystone',
    name: 'Keystone 3 Pro',
    maker: 'Keystone',
    logo: '/images/keystone.webp',
    hasFiles: false,
    hasBalance: false,
    pairingHint:
      'Open the menu, choose "Connect Software Wallet" and then "Decred Koban". It shows an animated QR code.',
    pairingCode: 'UR:DCR-ACCOUNTS',
  },
];

// signingDeviceInfo returns the device of a stored name. A watch-only wallet
// without one signs with the Passport Prime.
export const signingDeviceInfo = (name?: string | null): SigningDeviceInfo =>
  SIGNING_DEVICES.find((d) => d.id === name) ?? SIGNING_DEVICES[0];

// knownSigningDevice returns the device a name stands for, or null.
export const knownSigningDevice = (name?: string | null): SigningDevice | null =>
  SIGNING_DEVICES.find((d) => d.id === name)?.id ?? null;

// separateUrParts puts white space between UR codes pasted without any, as a
// one-line field strips the line breaks of a pasted series.
export const separateUrParts = (text: string): string => text.trim().replace(/(?!^)(ur:)/gi, ' $1').replace(/\s+/g, ' ');

// urLinesFile returns the parts of a code as the text of a .ur file, one part
// per line.
export const urLinesFile = (parts: string[]): string => parts.map((p) => p.toUpperCase()).join('\n') + '\n';
