// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useState } from 'react';
import { ChevronRight } from 'lucide-react';
import type { MixpoolRequest } from '../../services/api';
import { fmtDcr, fmtDcrTrim } from './format';
import { shorten } from '../../utils/text';

interface Props {
  requests: MixpoolRequest[];
}

// MixRequestDetails is the per-request drawer under the group summary.
export const MixRequestDetails = ({ requests }: Props) => {
  const [open, setOpen] = useState(false);
  const panelId = useId();

  return (
    <div className="border-t border-border/30 pt-3">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => setOpen(!open)}
        className="inline-flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground transition-colors rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/60"
      >
        <ChevronRight
          className={`h-4 w-4 motion-safe:transition-transform ${open ? 'rotate-90' : ''}`}
          aria-hidden="true"
        />
        Request details ({requests.length})
      </button>

      {open && (
        <div id={panelId} className="mt-3 overflow-x-auto rounded-lg border border-border/30">
          <table className="w-full text-xs">
            <caption className="sr-only">Pair requests in the mixing pool, yours first</caption>
            <thead className="bg-muted/10 text-muted-foreground">
              <tr className="text-left">
                <th scope="col" className="px-3 py-2 font-medium">
                  <span className="sr-only">Yours</span>
                </th>
                <th scope="col" className="px-3 py-2 font-medium text-right">Amount</th>
                <th scope="col" className="px-3 py-2 font-medium text-right">Outputs</th>
                <th scope="col" className="px-3 py-2 font-medium text-right">Input</th>
                <th scope="col" className="px-3 py-2 font-medium text-right">UTXOs</th>
                <th scope="col" className="px-3 py-2 font-medium text-right">Expiry block</th>
                <th scope="col" className="px-3 py-2 font-medium">Request</th>
                <th scope="col" className="px-3 py-2 font-medium">Identity</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border/20">
              {requests.map((r) => (
                <tr key={r.hash} data-testid="mix-request" className={r.mine ? 'bg-primary/5' : undefined}>
                  <td className="px-3 py-2">
                    {r.mine ? (
                      <span className="inline-flex items-center gap-1 text-primary font-semibold">
                        <span className="h-2 w-2 rounded-full bg-primary" aria-hidden="true" />
                        Yours
                      </span>
                    ) : (
                      <span className="sr-only">Other wallet</span>
                    )}
                  </td>
                  <td className="px-3 py-2 text-right font-mono tabular-nums whitespace-nowrap">{fmtDcr(r.mixAmount)}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{r.outputs}</td>
                  <td className="px-3 py-2 text-right font-mono tabular-nums whitespace-nowrap">{fmtDcrTrim(r.input)}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{r.utxos}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{r.expiry}</td>
                  <td className="px-3 py-2 font-mono whitespace-nowrap" title={r.hash}>
                    {shorten(r.hash)}
                  </td>
                  <td className="px-3 py-2 font-mono whitespace-nowrap max-w-[10rem] truncate" title={r.identity}>
                    {shorten(r.identity)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
};
