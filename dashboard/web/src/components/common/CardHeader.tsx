// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { IconTile, type IconTileTone } from './IconTile';

const variants = {
  card: { tile: 'md', heading: 'h3', title: 'text-lg font-semibold' },
  section: { tile: 'sm', heading: 'h2', title: 'text-xl font-semibold' },
} as const;

interface CardHeaderProps {
  icon: LucideIcon;
  title: ReactNode;
  subtitle?: ReactNode;
  // actions sit at the right of the header (buttons, links, a count badge).
  actions?: ReactNode;
  variant?: keyof typeof variants;
  tone?: IconTileTone;
  spin?: boolean;
  as?: 'h1' | 'h2' | 'h3';
  className?: string;
}

// CardHeader is the icon tile, title and muted subtitle that open a card.
export const CardHeader = ({
  icon,
  title,
  subtitle,
  actions,
  variant = 'card',
  tone,
  spin,
  as,
  className,
}: CardHeaderProps) => {
  const v = variants[variant];
  const Heading = as ?? v.heading;
  return (
    <div className={`flex items-center justify-between gap-3${className ? ` ${className}` : ''}`}>
      <div className="flex items-center gap-3 min-w-0">
        <IconTile icon={icon} size={v.tile} tone={tone} spin={spin} />
        <div className="min-w-0">
          <Heading className={v.title}>{title}</Heading>
          {subtitle && <div className="text-sm text-muted-foreground">{subtitle}</div>}
        </div>
      </div>
      {actions && <div className="flex items-center gap-2 shrink-0">{actions}</div>}
    </div>
  );
};
