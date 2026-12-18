// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';

const tones = {
  success: 'bg-success/10 text-success border-success/20',
  warning: 'bg-warning/10 text-warning border-warning/30',
  destructive: 'bg-destructive/10 text-destructive border-destructive/20',
  muted: 'bg-muted/30 text-muted-foreground border-border/50',
  primary: 'bg-primary/10 text-primary border-primary/20',
};

const sizes = {
  xs: 'gap-1 px-1.5 py-0.5 text-[10px] font-semibold',
  sm: 'gap-1 px-2 py-0.5 text-xs font-semibold',
  // md is the roomier connection pill beside a heading, in body weight.
  md: 'gap-1.5 px-2.5 py-1 text-xs',
};

export type StatusBadgeTone = keyof typeof tones;
export type StatusBadgeSize = keyof typeof sizes;

interface StatusBadgeProps {
  tone: StatusBadgeTone;
  size?: StatusBadgeSize;
  // title explains the status on hover.
  title?: string;
  // role="status" announces a badge whose state changes while it is on screen.
  role?: 'status';
  className?: string;
  children: ReactNode;
}

// StatusBadge is the rounded, toned pill that names a status; its tones match IconTile's.
export const StatusBadge = ({ tone, size = 'sm', title, role, className, children }: StatusBadgeProps) => (
  <span
    title={title}
    role={role}
    className={`inline-flex items-center rounded-full border whitespace-nowrap ${sizes[size]} ${tones[tone]}${className ? ` ${className}` : ''}`}
  >
    {children}
  </span>
);
