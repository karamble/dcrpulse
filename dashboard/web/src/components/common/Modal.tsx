// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, type FormEvent, type MouseEvent, type ReactNode } from 'react';
import { createPortal } from 'react-dom';

// Open modals by render order; Escape only reaches the latest one. Render
// order, not effect order: a nested modal's effect runs before its parent's.
const openModals = new Set<number>();
let renderSeq = 0;

const backdrops = {
  default: 'bg-black/50 backdrop-blur-sm',
  dark: 'bg-black/80 backdrop-blur-sm',
};

// Modal is the app's dialog shell, rendered into <body> so no ancestor's
// backdrop-filter traps it. Escape closes the topmost modal, a backdrop click
// only with closeOnBackdrop; nothing closes it while busy or without onClose.
// className styles the panel; as="form" makes the panel the form.
export const Modal = ({
  onClose,
  busy,
  closeOnBackdrop,
  backdrop = 'default',
  labelledBy,
  className,
  as = 'div',
  onSubmit,
  children,
}: {
  onClose?: () => void;
  busy?: boolean;
  closeOnBackdrop?: boolean;
  backdrop?: keyof typeof backdrops;
  labelledBy?: string;
  className?: string;
  as?: 'div' | 'form';
  onSubmit?: (e: FormEvent<HTMLFormElement>) => void;
  children: ReactNode;
}) => {
  const seq = useRef(0);
  if (seq.current === 0) seq.current = ++renderSeq;
  // Refs keep the key handler registered once while the props change.
  const closeRef = useRef(onClose);
  const busyRef = useRef(busy);
  closeRef.current = onClose;
  busyRef.current = busy;

  useEffect(() => {
    const self = seq.current;
    openModals.add(self);
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return;
      if (self !== Math.max(...openModals)) return;
      if (busyRef.current || !closeRef.current) return;
      closeRef.current();
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
      openModals.delete(self);
    };
  }, []);

  const onBackdrop = () => {
    if (closeOnBackdrop && !busy && onClose) onClose();
  };
  const panel = {
    role: 'dialog',
    'aria-modal': true,
    'aria-labelledby': labelledBy,
    className,
    onClick: (e: MouseEvent) => e.stopPropagation(),
  } as const;

  return createPortal(
    <div
      className={`fixed inset-0 z-50 flex items-center justify-center p-4 ${backdrops[backdrop]}`}
      onClick={onBackdrop}
    >
      {as === 'form' ? (
        <form {...panel} onSubmit={onSubmit}>
          {children}
        </form>
      ) : (
        <div {...panel}>{children}</div>
      )}
    </div>,
    document.body,
  );
};
