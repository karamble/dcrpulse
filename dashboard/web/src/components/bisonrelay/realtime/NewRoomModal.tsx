// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { Loader2, Minus, Plus, Users } from 'lucide-react';
import {
  createRTDTSession,
  inviteToRTDTSession,
  joinRTDTSession,
} from '../../../services/bisonrelayApi';
import { apiError } from '../../../utils/apiError';
import { filterContacts, useContacts, useUidSelection } from '../ContactList';
import { Modal } from '../../common/Modal';
import { ContactPicker } from './ContactPicker';
import { btn, DialogFooter, DialogHeader, FIELD, FieldLabel, INPUT, DIALOG_PANEL } from './ui';
import { Alert } from '../../common/Alert';

const MIN_SEATS = 2;
const MAX_SEATS = 32;

// NewRoomModal creates a group RTDT room: capacity, description, and an
// initial multi-select set of invitees. The room owner is auto-joined to
// the live audio on success.
export const NewRoomModal = ({
  onClose,
  onJoined,
}: {
  onClose: () => void;
  onJoined: (rv: string) => void;
}) => {
  const { contacts, error: loadErr } = useContacts();
  const [size, setSize] = useState(4);
  const [description, setDescription] = useState('');
  const { selected: selectedUids, toggle } = useUidSelection();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    if (size < 2) {
      setErr('Capacity must be at least 2');
      return;
    }
    setBusy(true);
    setErr(null);
    try {
      const sess = await createRTDTSession(size, description.trim());
      if (selectedUids.size > 0) {
        try {
          await inviteToRTDTSession(sess.rv, Array.from(selectedUids), true);
        } catch (e: any) {
          setErr(`Created, but invite failed: ${apiError(e, '')}`);
        }
      }
      try {
        await joinRTDTSession(sess.rv);
      } catch {
        /* allowed to fail if BR auto-joined us */
      }
      onJoined(sess.rv);
    } catch (e: any) {
      setErr(apiError(e, 'Create failed'));
      setBusy(false);
    }
  };

  const step = (by: number) => setSize((n) => Math.min(MAX_SEATS, Math.max(MIN_SEATS, n + by)));
  const stepper =
    'inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-border/60 text-foreground transition-colors hover:bg-muted/30 disabled:opacity-40';

  return (
    <Modal onClose={onClose} busy={busy} className={DIALOG_PANEL} labelledBy="rtdt-new-room-title">
      <form onSubmit={handleSubmit} className="flex flex-col min-h-0 flex-1">
        <div className="p-5 pb-3 space-y-4">
          <DialogHeader
            titleId="rtdt-new-room-title"
            icon={<Users className="h-5 w-5" />}
            title="New group room"
            subtitle="A room stays open for the people you invite. You join it as soon as it exists."
            onClose={onClose}
            busy={busy}
          />
          <div>
            <FieldLabel htmlFor="rtdt-new-room-desc">Name (optional)</FieldLabel>
            <input
              id="rtdt-new-room-desc"
              type="text"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              disabled={busy}
              maxLength={120}
              placeholder="What is this room about?"
              className={INPUT}
            />
          </div>
          <div>
            <FieldLabel htmlFor="rtdt-new-room-size">Seats, you included</FieldLabel>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => step(-1)}
                disabled={busy || size <= MIN_SEATS}
                aria-label="Fewer seats"
                className={stepper}
              >
                <Minus className="h-4 w-4" />
              </button>
              <input
                id="rtdt-new-room-size"
                type="number"
                min={MIN_SEATS}
                max={MAX_SEATS}
                value={size}
                onChange={(e) => setSize(Number(e.target.value))}
                disabled={busy}
                className={`${FIELD} w-20 text-center tabular-nums`}
              />
              <button
                type="button"
                onClick={() => step(1)}
                disabled={busy || size >= MAX_SEATS}
                aria-label="More seats"
                className={stepper}
              >
                <Plus className="h-4 w-4" />
              </button>
              <span className="ml-1 text-xs text-muted-foreground">up to {MAX_SEATS}</span>
            </div>
          </div>
          {(err || loadErr) && <Alert tone="error" className="break-words">{(err || loadErr) as string}</Alert>}
        </div>
        <div className="px-2 pb-2 flex-1 overflow-y-auto min-h-[120px]">
          <div className="px-3 mb-1 flex items-baseline justify-between text-xs">
            <span className="font-medium text-muted-foreground">Invite contacts</span>
            <span className="tabular-nums text-muted-foreground">
              {selectedUids.size} of {Math.max(0, size - 1)}
            </span>
          </div>
          {!loadErr && (
            <ContactPicker
              contacts={contacts && filterContacts(contacts)}
              emptyText="You can create an empty room and invite people later."
              busy={busy}
              selected={selectedUids}
              onToggle={(uid) => toggle(uid, size - 1)}
              isDisabled={(uid) => !selectedUids.has(uid) && selectedUids.size >= size - 1}
            />
          )}
        </div>
        <DialogFooter>
          <button type="button" onClick={onClose} disabled={busy} className={btn.secondary}>
            Cancel
          </button>
          <button type="submit" disabled={busy} className={btn.primary}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            Create and join
          </button>
        </DialogFooter>
      </form>
    </Modal>
  );
};
