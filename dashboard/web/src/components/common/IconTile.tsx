// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { LucideIcon } from 'lucide-react';

const sizes = {
  md: { tile: 'p-3 rounded-xl', icon: 'h-6 w-6' },
  sm: { tile: 'p-2 rounded-lg', icon: 'h-5 w-5' },
};

const tones = {
  primary: 'bg-primary/10 border-primary/20 text-primary',
  muted: 'bg-muted/10 border-border/50 text-muted-foreground',
  success: 'bg-success/10 border-success/20 text-success',
  warning: 'bg-warning/10 border-warning/30 text-warning',
  destructive: 'bg-destructive/10 border-destructive/20 text-destructive',
};

export type IconTileSize = keyof typeof sizes;
export type IconTileTone = keyof typeof tones;

interface IconTileProps {
  icon: LucideIcon;
  size?: IconTileSize;
  tone?: IconTileTone;
  spin?: boolean;
}

// IconTile is the tinted, bordered square that frames a card's icon.
export const IconTile = ({ icon: Icon, size = 'md', tone = 'primary', spin }: IconTileProps) => (
  <div className={`${sizes[size].tile} border shrink-0 ${tones[tone]}`}>
    <Icon className={`${sizes[size].icon}${spin ? ' animate-spin' : ''}`} aria-hidden="true" />
  </div>
);
