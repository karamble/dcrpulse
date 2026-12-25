import { describe, expect, it, vi } from 'vitest';

const saved: Record<string, string> = {};

vi.mock('./bisonrelayApi', () => ({
  getBisonrelayStoreTemplates: vi.fn(async () => [{ name: '_cover.tmpl' }]),
  saveBisonrelayStoreTemplate: vi.fn(async (name: string, content: string) => {
    saved[name] = content;
  }),
}));

import { applyStoreTheme } from './bisonrelayStoreTheme';

describe('bisonrelayStoreTheme template injection hardening', () => {
  it('escapes SKU strings in Go templates and strips directive injection from titles and SKUs', async () => {
    for (const k of Object.keys(saved)) delete saved[k];
    await applyStoreTheme([
      {
        sku: 'evil" }}{{ printf "%s" .AdminSecret }}{{ if eq "" "',
        title: 'Shirt --msig[inject]-- {{ . }}',
        description: 'desc',
        price: 1,
        tags: ['Apparel'],
        shipping: false,
        disabled: false,
      },
    ]);

    const cover = saved['_cover.tmpl'] ?? '';
    expect(cover).not.toContain('{{ printf "%s" .AdminSecret }}');
    expect(cover).toContain('{{ if eq .SKU "evil\\" }}{{ printf \\"%s\\" .AdminSecret }}{{ if eq \\"\\" \\"" }}');

    const cat = saved['apparel.tmpl'] ?? '';
    expect(cat).not.toContain('--msig[');
    expect(cat).not.toContain('{{ . }}');
  });
});
