// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, type ReactNode } from 'react';
import { X } from 'lucide-react';

// CallPanel is the side column next to the stage on wide screens and a bottom
// sheet on phones. It stays in the tree while closed, so a chat inside keeps
// listening.
export const CallPanel = ({
  open,
  title,
  onClose,
  children,
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
}) => {
  useEffect(() => {
    if (!open) return undefined;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  return (
    <>
      {open && (
        <div
          className="fixed inset-0 z-[60] bg-background/60 backdrop-blur-sm lg:hidden"
          onClick={onClose}
          aria-hidden
        />
      )}
      <aside
        aria-label={title}
        className={`${open ? 'flex' : 'hidden'} fixed inset-x-0 bottom-0 z-[61] max-h-[80vh] flex-col overflow-hidden rounded-t-2xl border border-border/50 bg-card shadow-2xl lg:sticky lg:top-3 lg:z-auto lg:max-h-[calc(100vh-8rem)] lg:w-80 lg:shrink-0 lg:rounded-2xl lg:shadow-none`}
      >
        <div className="mx-auto mt-2 h-1 w-10 rounded-full bg-muted lg:hidden" aria-hidden />
        <div className="flex items-center justify-between gap-2 border-b border-border/40 px-4 py-2.5">
          <h4 className="text-sm font-semibold">{title}</h4>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close panel"
            className="-mr-2 inline-flex h-10 w-10 items-center justify-center rounded-full text-muted-foreground hover:bg-muted/30 hover:text-foreground"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto pb-[env(safe-area-inset-bottom)]">{children}</div>
      </aside>
    </>
  );
};
