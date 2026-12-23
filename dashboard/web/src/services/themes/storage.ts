// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Browser cache of the active theme, used only for instant first paint. The
// server (global config) is the source of truth; this just avoids a flash of
// the default theme before the /api/themes response lands. The same key is
// read by the inline <script> in index.html (keep the key in sync).

import {
  COLOR_KEYS,
  THEME_SCHEMA_VERSION,
  Theme,
  ThemeColors,
  ThemeGradients,
  ThemeTypography,
} from './types';
import { isHslChannels } from './themeMath';

export const ACTIVE_THEME_CACHE_KEY = 'dcrpulse.theme.active';

const CSS_LENGTH = /^\d+(\.\d+)?(px|rem|em|%)$/;
export function safeCssLength(v: unknown): string | undefined {
  return typeof v === 'string' && CSS_LENGTH.test(v.trim()) ? v.trim() : undefined;
}

export function sanitizeStoredTheme(raw: unknown): Theme | null {
  if (!raw || typeof raw !== 'object') return null;
  const o = raw as Record<string, unknown>;
  if (o.schema !== THEME_SCHEMA_VERSION) return null;
  if (typeof o.id !== 'string' || !o.id.trim()) return null;
  const colorsIn = o.colors as Record<string, unknown> | undefined;
  if (!colorsIn || typeof colorsIn !== 'object') return null;
  const colors = {} as ThemeColors;
  for (const key of COLOR_KEYS) {
    const v = colorsIn[key];
    if (!isHslChannels(v)) return null;
    colors[key] = v;
  }
  const theme: Theme = {
    schema: THEME_SCHEMA_VERSION,
    id: o.id.trim(),
    name:
      typeof o.name === 'string' && o.name.trim()
        ? o.name.trim().slice(0, 60)
        : 'Custom theme',
    builtin: Boolean(o.builtin),
    appearance: o.appearance === 'light' ? 'light' : 'dark',
    colors,
  };
  if (o.gradients && typeof o.gradients === 'object') {
    const g = o.gradients as Record<string, unknown>;
    const grad: ThemeGradients = {};
    (['primaryFrom', 'primaryTo', 'cardFrom', 'cardTo'] as const).forEach((k) => {
      if (isHslChannels(g[k])) grad[k] = g[k];
    });
    if (Object.keys(grad).length) theme.gradients = grad;
  }
  if (o.typography && typeof o.typography === 'object') {
    const t = o.typography as Record<string, unknown>;
    const typ: ThemeTypography = {};
    if (isHslChannels(t.headingColor)) typ.headingColor = t.headingColor;
    if (typeof t.headingWeight === 'number' && Number.isFinite(t.headingWeight)) {
      typ.headingWeight = t.headingWeight;
    }
    (['heading1Size', 'heading2Size', 'heading3Size'] as const).forEach((k) => {
      const s = safeCssLength(t[k]);
      if (s) typ[k] = s;
    });
    if (Object.keys(typ).length) theme.typography = typ;
  }
  const radius = safeCssLength(o.radius);
  if (radius) theme.radius = radius;
  return theme;
}

export function cacheActiveTheme(theme: Theme): void {
  try {
    localStorage.setItem(ACTIVE_THEME_CACHE_KEY, JSON.stringify(theme));
  } catch {
    /* ignore quota / private-mode errors */
  }
}

export function readCachedActiveTheme(): Theme | null {
  try {
    const raw = localStorage.getItem(ACTIVE_THEME_CACHE_KEY);
    if (!raw) return null;
    return sanitizeStoredTheme(JSON.parse(raw));
  } catch {
    return null;
  }
}
