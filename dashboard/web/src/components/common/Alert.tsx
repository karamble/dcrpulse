// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { AlertCircle, AlertTriangle, CheckCircle2, Info, type LucideIcon } from 'lucide-react';

type Tone = 'error' | 'warning' | 'info' | 'success';
type Size = 'sm' | 'md' | 'lg';

const tones: Record<Tone, { box: string; icon: string; title: string; body: string; Icon: LucideIcon }> = {
  error: {
    box: 'bg-destructive/10 border-destructive/30',
    icon: 'text-destructive',
    title: 'text-destructive',
    body: 'text-destructive',
    Icon: AlertCircle,
  },
  warning: {
    box: 'bg-warning/10 border-warning/30',
    icon: 'text-warning',
    title: 'text-warning',
    body: 'text-foreground/80',
    Icon: AlertTriangle,
  },
  info: {
    box: 'bg-primary/10 border-primary/30',
    icon: 'text-primary',
    title: 'text-primary',
    body: 'text-foreground/80',
    Icon: Info,
  },
  success: {
    box: 'bg-success/10 border-success/30',
    icon: 'text-success',
    title: 'text-success',
    body: 'text-foreground/80',
    Icon: CheckCircle2,
  },
};

const sizes: Record<Size, { box: string; icon: string }> = {
  sm: { box: 'p-2.5 rounded-lg text-xs', icon: 'h-3.5 w-3.5' },
  md: { box: 'p-3 rounded-lg text-sm', icon: 'h-4 w-4' },
  lg: { box: 'p-4 rounded-xl text-sm', icon: 'h-4 w-4' },
};

interface AlertProps {
  tone: Tone;
  size?: Size;
  title?: ReactNode;
  // icon replaces the tone's default; null hides it.
  icon?: LucideIcon | null;
  // action renders at the right, e.g. a button.
  action?: ReactNode;
  // Errors default to role="alert"; other tones take a role only when given.
  role?: 'alert' | 'status';
  className?: string;
  children?: ReactNode;
}

// Alert is the app's status banner: a toned box with an icon, an optional
// title, the message and an optional action.
export const Alert = ({ tone, size = 'md', title, icon, action, role, className, children }: AlertProps) => {
  const t = tones[tone];
  const s = sizes[size];
  const Icon = icon === undefined ? t.Icon : icon;
  return (
    <div
      role={role ?? (tone === 'error' ? 'alert' : undefined)}
      className={`flex items-start gap-2 border ${t.box} ${s.box}${className ? ` ${className}` : ''}`}
    >
      {Icon && <Icon className={`${s.icon} ${t.icon} shrink-0 mt-0.5`} aria-hidden="true" />}
      <div className={`min-w-0 flex-1 ${t.body}`}>
        {title && <p className={`font-semibold ${t.title}`}>{title}</p>}
        {children}
      </div>
      {action && <div className="ml-auto shrink-0">{action}</div>}
    </div>
  );
};
