// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useMemo, useState } from 'react';
import { Loader2, UserPlus } from 'lucide-react';
import {
  RTDTSession,
  inviteToRTDTSession,
} from '../../../services/bisonrelayApi';
import { apiError } from '../../../utils/apiError';
import { filterContacts, useContacts, useUidSelection } from '../ContactList';
import { Modal } from '../../common/Modal';
import { ContactPicker } from './ContactPicker';
import { btn, DialogFooter, DialogHeader, DIALOG_PANEL } from './ui';
import { Alert } from '../../common/Alert';

// InviteToRoomModal lets an admin invite additional contacts to an
// existing RTDT session, filtering out any contact already in the
// member list. Capacity (size) caps how many can be selected.
export const InviteToRoomModal = ({
  session,
  onClose,
  onInvited,
}: {
  session: RTDTSession;
  onClose: () => void;
  onInvited: () => void;
}) => {
  const { contacts, error: loadErr } = useContacts();
  const { selected: selectedUids, toggle } = useUidSelection();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const memberUids = useMemo(() => new Set(session.members.map((m) => m.uid)), [session]);
  const remainingSeats = Math.max(0, session.size - session.members.length);

  const candidates = contacts && filterContacts(contacts).filter((c) => !memberUids.has(c.id?.identity ?? ''));

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || selectedUids.size === 0) return;
    setBusy(true);
    setErr(null);
    try {
      await inviteToRTDTSession(session.rv, Array.from(selectedUids), true);
      onInvited();
    } catch (e: any) {
      setErr(apiError(e, 'Invite failed'));
      setBusy(false);
    }
  };

  return (
    <Modal onClose={onClose} busy={busy} className={DIALOG_PANEL} labelledBy="rtdt-invite-title">
      <form onSubmit={handleSubmit} className="flex flex-col min-h-0 flex-1">
        <div className="p-5 pb-3 space-y-3">
          <DialogHeader
            titleId="rtdt-invite-title"
            icon={<UserPlus className="h-5 w-5" />}
            title="Invite to room"
            subtitle={`${remainingSeats} of ${session.size} seats free. Already in the room: ${session.members.length} members.`}
            onClose={onClose}
            busy={busy}
          />
          {(err || loadErr) && <Alert tone="error" className="break-words">{(err || loadErr) as string}</Alert>}
        </div>
        <div className="px-2 pb-2 flex-1 overflow-y-auto min-h-[120px]">
          {!loadErr && (
            <ContactPicker
              contacts={candidates}
              emptyText="Everyone you have KX'd with is already in this room."
              busy={busy}
              selected={selectedUids}
              onToggle={(uid) => toggle(uid, remainingSeats)}
              isDisabled={(uid) => !selectedUids.has(uid) && selectedUids.size >= remainingSeats}
            />
          )}
        </div>
        <DialogFooter>
          <button type="button" onClick={onClose} disabled={busy} className={btn.secondary}>
            Cancel
          </button>
          <button type="submit" disabled={busy || selectedUids.size === 0} className={btn.primary}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            Send {selectedUids.size} invite{selectedUids.size === 1 ? '' : 's'}
          </button>
        </DialogFooter>
      </form>
    </Modal>
  );
};
