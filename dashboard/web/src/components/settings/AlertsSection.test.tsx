import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../services/api', () => ({
  getAlertsSettings: vi.fn(),
  saveAlertsSettings: vi.fn(async () => {}),
}));

vi.mock('../../hooks/useAlerts', () => ({
  refreshAlertsSummary: vi.fn(),
}));

import { AlertsSection } from './AlertsSection';
import { getAlertsSettings, saveAlertsSettings } from '../../services/api';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('AlertsSection load-failure safety', () => {
  it('keeps toggles disabled and never saves empty opt-outs when initial load fails', async () => {
    vi.mocked(getAlertsSettings).mockRejectedValueOnce(new Error('network error'));

    render(<AlertsSection />);

    expect(await screen.findByText(/Failed to load alert settings/i)).toBeTruthy();
    const toggles = screen.getAllByRole('button', { name: /^(On|Off)$/ }) as HTMLButtonElement[];
    expect(toggles.length).toBeGreaterThan(0);
    for (const btn of toggles) {
      expect(btn.disabled).toBe(true);
      fireEvent.click(btn);
    }
    expect(saveAlertsSettings).not.toHaveBeenCalled();

    // Retry succeeds and loads persisted opt-outs before enabling toggles.
    vi.mocked(getAlertsSettings).mockResolvedValueOnce({ schema: 1, disabled: ['node'] });
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => {
      const updated = screen.getAllByRole('button', { name: /^(On|Off)$/ }) as HTMLButtonElement[];
      expect(updated[0].disabled).toBe(false);
      expect(updated[0].textContent).toBe('Off');
    });
  });
});
