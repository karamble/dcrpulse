// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Loader2 } from 'lucide-react';

interface SpinnerProps {
  // className sizes the spinner, e.g. "h-8 w-8".
  className?: string;
  // label names the wait for screen readers; without it the spinner is hidden.
  label?: string;
}

// Spinner is the loading indicator: the same Loader2 the rest of the app spins.
export const Spinner = ({ className = 'h-8 w-8', label }: SpinnerProps) => (
  <Loader2
    className={`${className} animate-spin text-primary`}
    role={label ? 'status' : undefined}
    aria-label={label}
    aria-hidden={label ? undefined : true}
  />
);
