import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ThemeProvider, useTheme } from './ThemeProvider';
import { getThemeStore } from './client';
import { ACTIVE_THEME_CACHE_KEY } from './storage';
import { PULSE_THEME_ID } from './builtins';

vi.mock('./client', () => ({
  getThemeStore: vi.fn(),
  saveThemeStore: vi.fn(async () => {}),
}));

const Probe = () => {
  const { active, loading } = useTheme();
  return <div data-testid="probe">{loading ? 'loading' : active.id}</div>;
};

const storeMap = new Map<string, string>();

beforeEach(() => {
  storeMap.clear();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => storeMap.get(k) ?? null,
    setItem: (k: string, v: string) => {
      storeMap.set(k, v);
    },
    removeItem: (k: string) => {
      storeMap.delete(k);
    },
    clear: () => {
      storeMap.clear();
    },
  });
});

afterEach(() => {
  cleanup();
  storeMap.clear();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe('ThemeProvider malformed persisted theme resilience', () => {
  it('drops malformed server custom themes and falls back to Pulse instead of crashing', async () => {
    vi.mocked(getThemeStore).mockResolvedValueOnce({
      schema: 1,
      activeThemeId: 'custom-bad',
      customThemes: [{ id: 'custom-bad' } as any],
    });

    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    );

    expect(document.documentElement.getAttribute('data-theme')).toBe(PULSE_THEME_ID);
    await waitFor(() => {
      expect(screen.getByTestId('probe').textContent).toBe(PULSE_THEME_ID);
    });
  });

  it('ignores malformed localStorage active theme cache entries instead of throwing on mount', async () => {
    localStorage.setItem(
      ACTIVE_THEME_CACHE_KEY,
      JSON.stringify({ schema: 1, id: 'custom-corrupt', colors: { background: 123 } }),
    );
    vi.mocked(getThemeStore).mockResolvedValueOnce({
      schema: 1,
      activeThemeId: PULSE_THEME_ID,
      customThemes: [],
    });

    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    );

    expect(document.documentElement.getAttribute('data-theme')).toBe(PULSE_THEME_ID);
    await waitFor(() => {
      expect(screen.getByTestId('probe').textContent).toBe(PULSE_THEME_ID);
    });
  });

  it('reloads server themes when auth transitions to authenticated after an initial 401', async () => {
    vi.mocked(getThemeStore)
      .mockRejectedValueOnce(new Error('401 Unauthorized'))
      .mockResolvedValueOnce({
        schema: 1,
        activeThemeId: 'daybreak',
        customThemes: [],
      });

    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId('probe').textContent).toBe(PULSE_THEME_ID);
    });

    window.dispatchEvent(new Event('dcrpulse:auth-authenticated'));

    await waitFor(() => {
      expect(screen.getByTestId('probe').textContent).toBe('daybreak');
    });
  });
});
