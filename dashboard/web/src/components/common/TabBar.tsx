// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import type { LucideIcon } from 'lucide-react';

export interface Tab<K extends string> {
  key: K;
  label: ReactNode;
  icon?: LucideIcon;
  // to makes the tab a route link; without it the tab is a button.
  to?: string;
  accessKey?: string;
  title?: string;
}

const sizes = {
  page: 'px-4 py-2 whitespace-nowrap shrink-0',
  section: 'inline-flex items-center gap-2 px-4 py-2 whitespace-nowrap shrink-0 text-sm',
  inline: 'px-3 py-1.5 text-sm',
};

interface TabBarProps<K extends string> {
  tabs: Tab<K>[];
  active: K;
  onSelect?: (key: K) => void;
  size?: keyof typeof sizes;
  // trailing sits at the right, outside the scrolling tabs (e.g. a bell).
  trailing?: ReactNode;
  // bleed runs the tabs to the screen edge on mobile, inside the page padding.
  bleed?: boolean;
  className?: string;
}

// TabBar is the underlined tab row used by pages and panels: route links or
// buttons, with the active tab underlined in the primary colour.
export const TabBar = <K extends string>({
  tabs,
  active,
  onSelect,
  size = 'page',
  trailing,
  bleed,
  className,
}: TabBarProps<K>) => {
  const routed = tabs.some((t) => t.to);
  return (
    <nav
      className={`flex items-center gap-2 border-b border-border${bleed ? ' -mx-3 sm:mx-0' : ''}${className ? ` ${className}` : ''}`}
    >
      <div
        role={routed ? undefined : 'tablist'}
        className={`flex gap-2 overflow-x-auto overflow-y-hidden${bleed ? ' px-3 sm:px-0' : ''}`}
      >
        {tabs.map((tab) => {
          const isActive = tab.key === active;
          const Icon = tab.icon;
          const cls = `${sizes[size]} border-b-2 transition-colors ${
            isActive
              ? 'border-primary text-primary font-semibold'
              : 'border-transparent text-muted-foreground hover:text-foreground'
          }`;
          const body = (
            <>
              {Icon && <Icon className="h-4 w-4" aria-hidden="true" />}
              {tab.label}
            </>
          );
          return tab.to ? (
            <Link
              key={tab.key}
              to={tab.to}
              accessKey={tab.accessKey}
              title={tab.title}
              aria-current={isActive ? 'page' : undefined}
              className={cls}
            >
              {body}
            </Link>
          ) : (
            <button
              key={tab.key}
              type="button"
              role="tab"
              aria-selected={isActive}
              accessKey={tab.accessKey}
              title={tab.title}
              onClick={() => onSelect?.(tab.key)}
              className={cls}
            >
              {body}
            </button>
          );
        })}
      </div>
      {trailing && (
        <div className={`ml-auto flex items-center gap-1 shrink-0${bleed ? ' pr-3 sm:pr-0' : ''}`}>{trailing}</div>
      )}
    </nav>
  );
};
