// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import { ConfirmDialog } from './ConfirmDialog';

export interface ConfirmOptions {
  title: string;
  body: ReactNode;
  confirmLabel: string;
  // cancelLabel replaces "Cancel" where it would read like the action itself.
  cancelLabel?: string;
  tone?: 'default' | 'danger';
}

export interface AlertOptions {
  title: string;
  body: ReactNode;
}

interface Request {
  id: number;
  opts: ConfirmOptions;
  alertOnly: boolean;
  settle: (ok: boolean) => void;
}

interface Dialogs {
  confirm: (opts: ConfirmOptions) => Promise<boolean>;
  alert: (opts: AlertOptions) => Promise<void>;
}

const DialogContext = createContext<Dialogs | null>(null);
let nextId = 0;

// DialogProvider shows in-app confirm and alert dialogs, one at a time, in
// place of the browser's blocking window.confirm and window.alert.
export const DialogProvider = ({ children }: { children: ReactNode }) => {
  const [queue, setQueue] = useState<Request[]>([]);

  const enqueue = useCallback((opts: ConfirmOptions, alertOnly: boolean) => {
    return new Promise<boolean>((resolve) => {
      const req: Request = {
        id: ++nextId,
        opts,
        alertOnly,
        settle: (ok) => {
          resolve(ok);
          setQueue((q) => q.filter((r) => r !== req));
        },
      };
      setQueue((q) => [...q, req]);
    });
  }, []);

  const dialogs = useMemo<Dialogs>(
    () => ({
      confirm: (opts) => enqueue(opts, false),
      alert: async (opts) => {
        await enqueue({ ...opts, confirmLabel: 'OK' }, true);
      },
    }),
    [enqueue],
  );

  const current = queue[0];
  return (
    <DialogContext.Provider value={dialogs}>
      {children}
      {current && (
        <ConfirmDialog
          key={current.id}
          title={current.opts.title}
          body={current.opts.body}
          confirmLabel={current.opts.confirmLabel}
          cancelLabel={current.opts.cancelLabel}
          tone={current.opts.tone}
          alertOnly={current.alertOnly}
          onConfirm={() => current.settle(true)}
          onClose={() => current.settle(false)}
        />
      )}
    </DialogContext.Provider>
  );
};

const useDialogs = (): Dialogs => {
  const ctx = useContext(DialogContext);
  if (!ctx) throw new Error('dialog hooks need a DialogProvider');
  return ctx;
};

// useConfirm returns an async confirm: true when the user confirms.
export const useConfirm = () => useDialogs().confirm;

// useAlert returns an async alert that resolves once it is acknowledged.
export const useAlert = () => useDialogs().alert;
