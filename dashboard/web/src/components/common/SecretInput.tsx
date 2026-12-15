// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { forwardRef, type InputHTMLAttributes } from 'react';
import { secretFieldProps } from '../../utils/secretField';

type Props = Omit<
  InputHTMLAttributes<HTMLInputElement>,
  'type' | 'autoComplete' | 'spellCheck' | 'autoCorrect' | 'autoCapitalize'
> & {
  // revealed shows the secret as plain text (a show/hide toggle).
  revealed?: boolean;
};

// SecretInput is the only password field: secretFieldProps go last so no
// caller can add a hint that lets a browser or extension fill or save it.
export const SecretInput = forwardRef<HTMLInputElement, Props>(({ revealed, ...rest }, ref) => (
  <input ref={ref} {...rest} type={revealed ? 'text' : 'password'} {...secretFieldProps} />
));

SecretInput.displayName = 'SecretInput';
