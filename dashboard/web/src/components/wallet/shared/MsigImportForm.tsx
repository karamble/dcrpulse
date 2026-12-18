// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useRef, useState, type ReactNode } from 'react';
import { Loader2 } from 'lucide-react';
import { apiError } from '../../../utils/apiError';
import { Alert } from '../../common/Alert';

// MsigImportForm takes one hand-carried coordination message, pasted or opened
// from a file. attribution holds the field naming who handed it over.
export const MsigImportForm = ({
  label,
  placeholder,
  attribution,
  ready,
  errorFallback,
  onImport,
}: {
  // label names the message field for screen readers.
  label: string;
  placeholder: string;
  attribution: ReactNode;
  // ready is false until the attribution is filled in.
  ready: boolean;
  errorFallback: string;
  // onImport may return a sentence to show once the message is in.
  onImport: (body: string) => Promise<string | void>;
}) => {
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [result, setResult] = useState<string | null>(null);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const textId = useId();

  const submit = async () => {
    if (busy || !text.trim() || !ready) return;
    setBusy(true);
    setErr(null);
    setResult(null);
    try {
      const done = await onImport(text);
      setText('');
      if (done) setResult(done);
    } catch (e: any) {
      setErr(apiError(e, errorFallback));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-2">
      <label htmlFor={textId} className="sr-only">
        {label}
      </label>
      <textarea
        id={textId}
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={placeholder}
        className="w-full h-24 px-3 py-2 rounded-lg bg-background border border-border font-mono text-xs focus:outline-none focus:border-primary"
      />
      {attribution}
      <input
        ref={fileRef}
        type="file"
        accept=".txt,.msig,text/plain"
        className="hidden"
        onChange={async (e) => {
          const file = e.target.files?.[0];
          e.target.value = '';
          if (file) setText((await file.text()).trim());
        }}
      />
      <div className="flex items-center gap-2 flex-wrap">
        <button
          type="button"
          onClick={() => fileRef.current?.click()}
          className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm"
        >
          Open file...
        </button>
        <button
          type="button"
          onClick={submit}
          disabled={busy || !text.trim() || !ready}
          className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 disabled:cursor-not-allowed inline-flex items-center gap-2"
        >
          {busy && <Loader2 className="h-4 w-4 animate-spin" />}
          Import
        </button>
      </div>
      {result && (
        <Alert tone="success" size="sm" role="status">
          {result}
        </Alert>
      )}
      {err && (
        <Alert tone="error" size="sm">
          {err}
        </Alert>
      )}
    </div>
  );
};
