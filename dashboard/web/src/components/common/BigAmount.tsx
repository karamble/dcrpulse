// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { fmtAmtParts } from '../../utils/amounts';

interface Props {
  amount: number;
  // Classes for the trailing decimals, sized for the surrounding text.
  extraClassName: string;
  decimals?: number;
}

// BigAmount renders an amount in the big-balance style: integer and two
// decimals at the surrounding size, the rest smaller. The unit is the caller's.
export const BigAmount = ({ amount, extraClassName, decimals = 8 }: Props) => {
  const parts = fmtAmtParts(amount, decimals);
  return (
    <>
      {parts.integer}.{parts.mainDecimals}
      <span className={extraClassName}>{parts.extraDecimals}</span>
    </>
  );
};
