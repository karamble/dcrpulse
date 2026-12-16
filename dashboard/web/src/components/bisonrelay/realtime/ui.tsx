// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { X } from 'lucide-react';

// The Realtime tab's shared look: buttons, icon circles and dialog
// parts, so the room list, the dialogs and the call speak one language.

const BTN =
  'inline-flex min-h-[44px] items-center justify-center gap-2 rounded-full text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-50';

export const btn = {
  primary: `${BTN} bg-gradient-primary px-5 font-semibold text-primary-foreground shadow-sm hover:opacity-90`,
  secondary: `${BTN} border border-border/60 px-4 text-foreground hover:bg-muted/30`,
  danger: `${BTN} bg-destructive px-5 font-semibold text-destructive-foreground hover:bg-destructive/90`,
};

const CIRCLE_TONE = {
  primary: 'bg-primary/15 text-primary',
  warning: 'bg-warning/15 text-warning',
  muted: 'bg-muted/40 text-muted-foreground',
};
const CIRCLE_SIZE = { sm: 'h-10 w-10', md: 'h-12 w-12', lg: 'h-16 w-16' };

export const IconCircle = ({
  children,
  tone = 'primary',
  size = 'md',
}: {
  children: ReactNode;
  tone?: keyof typeof CIRCLE_TONE;
  size?: keyof typeof CIRCLE_SIZE;
}) => (
  <span
    className={`inline-flex shrink-0 items-center justify-center rounded-full ${CIRCLE_TONE[tone]} ${CIRCLE_SIZE[size]}`}
  >
    {children}
  </span>
);



// DIALOG_PANEL styles a Modal panel: full width on phones, a card from sm up.
export const DIALOG_PANEL =
  'w-full max-w-md rounded-2xl bg-card border border-border/50 shadow-2xl flex flex-col max-h-[85vh]';

export const DialogHeader = ({
  icon,
  title,
  subtitle,
  onClose,
  busy,
  titleId,
}: {
  icon: ReactNode;
  title: string;
  subtitle?: ReactNode;
  onClose: () => void;
  busy?: boolean;
  // titleId names the dialog through the Modal's labelledBy.
  titleId?: string;
}) => (
  <div className="flex items-start gap-3">
    <IconCircle size="sm">{icon}</IconCircle>
    <div className="min-w-0 flex-1 pt-0.5">
      <h3 id={titleId} className="text-base font-semibold">{title}</h3>
      {subtitle && <p className="mt-0.5 text-xs text-muted-foreground">{subtitle}</p>}
    </div>
    <button
      type="button"
      onClick={onClose}
      disabled={busy}
      className="-mr-2 -mt-1 inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-muted/30 hover:text-foreground disabled:opacity-40"
      aria-label="Close"
    >
      <X className="h-4 w-4" />
    </button>
  </div>
);

// DialogFooter holds a dialog's actions; on phones they split the width.
export const DialogFooter = ({ children }: { children: ReactNode }) => (
  <div className="grid grid-cols-2 gap-2 border-t border-border/40 p-3 sm:flex sm:justify-end">{children}</div>
);

export const FieldLabel = ({ htmlFor, children }: { htmlFor?: string; children: ReactNode }) => (
  <label htmlFor={htmlFor} className="mb-1.5 block text-xs font-medium text-muted-foreground">
    {children}
  </label>
);

// FIELD is a text field without a width; INPUT is the full-width one.
export const FIELD =
  'min-h-[44px] px-3 rounded-xl bg-background border border-border text-foreground text-sm focus:outline-none focus:border-primary disabled:opacity-50';
export const INPUT = `w-full ${FIELD}`;
