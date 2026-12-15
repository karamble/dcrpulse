// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Copy, Check } from 'lucide-react';
import { useClipboard } from '../../hooks/useClipboard';

interface CopyButtonProps {
  text: string;
  label?: string;
  // iconOnly shows just the check once copied, no "Copied!" text.
  iconOnly?: boolean;
  className?: string;
  iconClassName?: string;
}

export const CopyButton = ({
  text,
  label,
  iconOnly,
  className = 'inline-flex items-center gap-1 px-2 py-1 rounded hover:bg-muted/20 transition-colors text-xs',
  iconClassName = 'h-3 w-3',
}: CopyButtonProps) => {
  const { copy, isCopied } = useClipboard();
  const copied = isCopied();

  return (
    <button
      type="button"
      onClick={() => void copy(text)}
      className={className}
      title={label || 'Copy to clipboard'}
    >
      {copied ? (
        <>
          <Check className={`${iconClassName} text-success`} />
          {!iconOnly && <span className="text-success">Copied!</span>}
        </>
      ) : (
        <>
          <Copy className={`${iconClassName} text-muted-foreground`} />
          {label && !iconOnly && <span className="text-muted-foreground">{label}</span>}
        </>
      )}
    </button>
  );
};
