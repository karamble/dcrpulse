// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { ReactNode, useId, useState } from 'react';
import { ChevronRight, type LucideIcon } from 'lucide-react';

interface Props {
  title: string;
  hint?: string;
  icon: LucideIcon;
  defaultOpen?: boolean;
  // Children mount only while open.
  children: ReactNode;
}

export const CollapsibleCard = ({ title, hint, icon: Icon, defaultOpen = false, children }: Props) => {
  const [open, setOpen] = useState(defaultOpen);
  const panelId = useId();
  return (
    <section className="rounded-xl bg-gradient-card border border-border/50 overflow-hidden">
      <h3>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={panelId}
          onClick={() => setOpen(!open)}
          className="w-full flex items-center gap-3 px-5 py-4 text-left hover:bg-muted/10 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary/50"
        >
          <ChevronRight
            className={`h-4 w-4 shrink-0 text-muted-foreground motion-safe:transition-transform ${open ? 'rotate-90' : ''}`}
            aria-hidden="true"
          />
          <Icon className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span className="flex-1 min-w-0">
            <span className="block text-sm font-semibold text-foreground">{title}</span>
            {hint && <span className="block text-xs font-normal text-muted-foreground">{hint}</span>}
          </span>
        </button>
      </h3>
      {open && (
        <div id={panelId} className="px-5 pb-5 pt-4 border-t border-border/30">
          {children}
        </div>
      )}
    </section>
  );
};
