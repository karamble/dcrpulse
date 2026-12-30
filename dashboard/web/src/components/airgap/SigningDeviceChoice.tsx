// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useState } from 'react';
import { Modal } from '../common/Modal';
import { SIGNING_DEVICES, signingDeviceInfo, type SigningDevice } from '../../utils/signingDevice';

interface SigningDeviceChoiceProps {
  value: SigningDevice | null;
  onChange: (device: SigningDevice) => void;
  // detected marks the device the pairing export told of.
  detected?: SigningDevice | null;
  disabled?: boolean;
  name?: string;
}

// SigningDeviceChoice lets the user pick the air-gapped device a watch-only
// wallet signs with.
export const SigningDeviceChoice = ({ value, onChange, detected, disabled, name }: SigningDeviceChoiceProps) => {
  const groupName = useId();
  return (
    <div role="radiogroup" aria-label="Signing device" className="grid gap-2 sm:grid-cols-2">
      {SIGNING_DEVICES.map((d) => {
        const selected = value === d.id;
        return (
          <label
            key={d.id}
            className={`flex items-start gap-3 p-3 rounded-lg border cursor-pointer transition-colors ${
              selected ? 'border-primary bg-primary/5' : 'border-border/50 bg-muted/5 hover:border-primary/50'
            } ${disabled ? 'opacity-60 cursor-not-allowed' : ''}`}
          >
            <input
              type="radio"
              name={name ?? groupName}
              value={d.id}
              checked={selected}
              disabled={disabled}
              onChange={() => onChange(d.id)}
              className="mt-1 accent-primary"
            />
            <span className="min-w-0">
              <span className="flex items-center gap-2 flex-wrap">
                <span className="text-sm font-medium">{d.name}</span>
                {detected === d.id && (
                  <span className="text-xs px-1.5 py-0.5 rounded bg-success/10 border border-success/30 text-success">
                    Detected
                  </span>
                )}
              </span>
              <span className="block text-xs text-muted-foreground">
                {d.maker}
                {d.hasFiles ? ' - QR codes and files' : ' - QR codes'}
              </span>
            </span>
          </label>
        );
      })}
    </div>
  );
};

interface SigningDeviceDialogProps {
  // detected is the device the export told of; null when it told none.
  detected: SigningDevice | null;
  initial: SigningDevice | null;
  title?: string;
  confirmLabel?: string;
  busy?: boolean;
  error?: string | null;
  onConfirm: (device: SigningDevice) => void;
  onClose: () => void;
}

// SigningDeviceDialog asks which device a watch-only wallet signs with, with
// the detected one selected.
export const SigningDeviceDialog = ({
  detected,
  initial,
  title,
  confirmLabel = 'Use this device',
  busy,
  error,
  onConfirm,
  onClose,
}: SigningDeviceDialogProps) => {
  const titleId = useId();
  const [choice, setChoice] = useState<SigningDevice | null>(initial ?? detected);
  const heading = title ?? (detected ? `${signingDeviceInfo(detected).name} detected` : 'Which device signs for this wallet?');
  return (
    <Modal
      onClose={onClose}
      busy={busy}
      labelledBy={titleId}
      className="bg-background border border-border/50 rounded-xl shadow-2xl max-w-lg w-full p-6 space-y-4"
    >
      <h2 id={titleId} className="text-lg font-semibold">
        {heading}
      </h2>
      <p className="text-sm text-muted-foreground">
        {detected
          ? 'The pairing code names its device. Confirm it, or choose the other one. The wallet writes every request in the form its signing device reads.'
          : 'An account key does not name its device. Choose the one that holds the key. The wallet writes every request in the form its signing device reads.'}
      </p>
      <SigningDeviceChoice value={choice} onChange={setChoice} detected={detected} disabled={busy} />
      {error && <p className="text-sm text-destructive break-words">{error}</p>}
      <div className="flex justify-end gap-2">
        <button
          type="button"
          onClick={onClose}
          disabled={busy}
          className="px-4 py-2 rounded-lg border border-border/50 text-sm hover:bg-muted/10 disabled:opacity-50"
        >
          Cancel
        </button>
        <button
          type="button"
          onClick={() => choice && onConfirm(choice)}
          disabled={busy || !choice}
          className="px-4 py-2 rounded-lg bg-primary text-primary-foreground text-sm font-medium hover:bg-primary/90 disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {busy ? 'Saving...' : confirmLabel}
        </button>
      </div>
    </Modal>
  );
};
