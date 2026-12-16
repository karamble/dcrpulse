// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

const ATOMS_PER_DCR = 1e8;

// toDcr converts an atom count to DCR.
export const toDcr = (atoms: number): number => atoms / ATOMS_PER_DCR;

// formatAtoms renders an atom count with a fixed number of decimals. The name
// states the input unit: components that already hold DCR use formatDcr.
export const formatAtoms = (atoms: number, decimals = 8): string =>
  toDcr(atoms).toFixed(decimals);

// formatAtomsTrimmed renders an atom count without trailing zeros.
export const formatAtomsTrimmed = (atoms: number): string =>
  formatAtoms(atoms).replace(/\.?0+$/, '');

// formatAtomsDcr renders an atom count with 8 decimals and the unit.
export const formatAtomsDcr = (atoms: number): string => `${formatAtoms(atoms)} DCR`;

// formatDcr renders a value already in DCR, such as the wallet's balances.
export const formatDcr = (dcr: number, decimals = 8): string => dcr.toFixed(decimals);

// fmtAmtParts splits an amount for the big-balance style (BigAmount): integer
// and first two decimals render large, the remaining precision smaller.
export const fmtAmtParts = (
  qty: number,
  decimals = 8,
): { integer: string; mainDecimals: string; extraDecimals: string } => {
  const [integerPart, decimalPart] = qty.toFixed(decimals).split('.');
  return {
    integer: parseInt(integerPart, 10).toLocaleString('en-US'),
    mainDecimals: decimalPart.substring(0, 2),
    extraDecimals: decimalPart.substring(2),
  };
};

// DCR_AMOUNT_RE is the shape of a typed amount: digits and up to eight decimals.
const DCR_AMOUNT_RE = /^\d*\.?\d{0,8}$/;

// isDcrAmountInput reports whether text is acceptable while typing an amount:
// digits and up to eight decimals, so "0." and "." pass on the way to "0.5".
export const isDcrAmountInput = (raw: string): boolean => DCR_AMOUNT_RE.test(raw.trim());

export interface AmountRules {
  // optional accepts an empty field; allowZero accepts a zero amount.
  optional?: boolean;
  allowZero?: boolean;
}

// validateDcrAmount checks the shape of a user-typed DCR amount, returning the
// message to show or null. Anything but digits and up to eight decimals is
// refused, so the exponent and hex forms Number() accepts cannot slip through.
// The supply ceiling is not checked here; the daemons own that.
export const validateDcrAmount = (
  raw: string,
  { optional = false, allowZero = false }: AmountRules = {},
): string | null => {
  const trimmed = raw.trim();
  if (!trimmed) return optional ? null : 'Amount required';
  if (!DCR_AMOUNT_RE.test(trimmed)) return 'Use a positive number with up to 8 decimals';
  const n = Number(trimmed);
  if (!Number.isFinite(n) || (allowZero ? n < 0 : n <= 0)) {
    return allowZero ? 'Amount must be zero or positive' : 'Amount must be positive';
  }
  return null;
};

// parseDcrAmount validates and converts in one step. atoms is 0 when invalid.
export const parseDcrAmount = (
  raw: string,
  rules: AmountRules = {},
): { atoms: number; error: string | null } => {
  const error = validateDcrAmount(raw, rules);
  if (error) return { atoms: 0, error };
  return { atoms: Math.round(Number(raw.trim()) * ATOMS_PER_DCR), error: null };
};
