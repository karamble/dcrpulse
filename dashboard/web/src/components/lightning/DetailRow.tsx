// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { CopyButton } from '../common/CopyButton';

interface DetailRowProps {
  label: string;
  value: ReactNode;
  // copyValue adds a copy icon after the value.
  copyValue?: string;
  mono?: boolean;
}

// DetailRow is one label and value line of the Lightning detail views.
export const DetailRow = ({ label, value, copyValue, mono }: DetailRowProps) => (
  <div className="flex items-start justify-between gap-3 py-2 border-b border-border/40 last:border-b-0">
    <span className="text-xs uppercase tracking-wide text-muted-foreground shrink-0">{label}</span>
    <span className={`text-sm text-right break-all ${mono ? 'font-mono' : ''}`}>
      {value}
      {copyValue !== undefined && (
        <CopyButton
          text={copyValue}
          iconOnly
          className="ml-2 inline-flex items-center hover:text-foreground"
          iconClassName="h-3.5 w-3.5"
        />
      )}
    </span>
  </div>
);
