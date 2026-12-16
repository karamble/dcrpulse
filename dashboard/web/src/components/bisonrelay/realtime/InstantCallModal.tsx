// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState, type ReactNode } from 'react';
import { Loader2, Phone, Search, Video } from 'lucide-react';
import {
  BisonrelayContact,
  createInstantRTDTSession,
} from '../../../services/bisonrelayApi';
import { apiError } from '../../../utils/apiError';
import { AuthorAvatar } from '../AuthorAvatar';
import { displayNick } from '../bisonrelayNick';
import { filterContacts, useContacts } from '../ContactList';
import { Modal } from '../../common/Modal';
import { setStartWithCamera } from './callIntent';
import { DialogHeader, INPUT, DIALOG_PANEL } from './ui';
import { Alert } from '../../common/Alert';

// InstantCallModal lets the user start a 1:1 instant call with a contact, as
// an audio call or a video call. On success, the wrapper component routes to
// the active call view via onJoined(rv).
export const InstantCallModal = ({
  onClose,
  onJoined,
}: {
  onClose: () => void;
  onJoined: (rv: string) => void;
}) => {
  const { contacts, error: loadErr } = useContacts();
  const [query, setQuery] = useState('');
  // pending is the call being placed, e.g. "video:<uid>"; it locks the list.
  const [pending, setPending] = useState<string | null>(null);
  const busy = pending !== null;
  const [err, setErr] = useState<string | null>(null);

  const handleCall = async (c: BisonrelayContact, withCamera: boolean) => {
    const uid = c.id?.identity;
    if (!uid || busy) return;
    setPending(`${withCamera ? 'video' : 'audio'}:${uid}`);
    setErr(null);
    try {
      const sess = await createInstantRTDTSession([uid]);
      // The call view reads this once when it opens.
      if (withCamera) setStartWithCamera(sess.rv, true);
      // Deliberately no join here. Bison Relay joins the caller itself once
      // the callee accepts, after it has sent out the publisher keys; joining
      // sooner would put us on the wire before the callee can decrypt us.
      onJoined(sess.rv);
    } catch (e: any) {
      setErr(apiError(e, 'Call failed'));
      setPending(null);
    }
  };

  const filtered = contacts && filterContacts(contacts, query);

  return (
    <Modal onClose={onClose} busy={busy} className={DIALOG_PANEL} labelledBy="rtdt-instant-call-title" closeOnBackdrop>
      <div className="p-5 pb-3 space-y-3">
        <DialogHeader
            titleId="rtdt-instant-call-title"
          icon={<Phone className="h-5 w-5" />}
          title="Start a call"
          subtitle="Call a contact with audio only or with your camera on. They get an invite, and both sides join by themselves once they answer."
          onClose={onClose}
          busy={busy}
        />
        <div className="relative">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <input
            type="text"
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search contacts…"
            aria-label="Search contacts"
            disabled={busy}
            className={`${INPUT} pl-9`}
          />
        </div>
        {err && <Alert tone="error" className="break-words">{err}</Alert>}
        {loadErr && <Alert tone="error" className="break-words">{loadErr}</Alert>}
      </div>
      <div className="flex-1 overflow-y-auto px-2 pb-2 min-h-[120px]">
        {!loadErr && filtered === null && (
          <div className="flex items-center gap-2 text-xs text-muted-foreground px-3 py-4">
            <Loader2 className="h-3 w-3 animate-spin" />
            <span>Loading contacts…</span>
          </div>
        )}
        {!loadErr && filtered && filtered.length === 0 && (
          <p className="text-xs text-muted-foreground px-3 py-4 text-center">
            {contacts && contacts.length === 0
              ? 'You have no contacts yet. KX with someone first.'
              : 'No contacts match your search.'}
          </p>
        )}
        {!loadErr &&
          filtered?.map((c) => {
            const uid = c.id?.identity ?? '';
            const nick = displayNick(c);
            return (
              <div key={uid} className="flex items-center gap-2.5 rounded-lg px-3 py-1.5 hover:bg-muted/20">
                <AuthorAvatar uid={uid} nick={nick} avatarB64={c.id?.avatar} size="sm" />
                <span className="min-w-0 flex-1 truncate text-sm text-foreground">{nick}</span>
                <CallButton
                  label={`Audio call with ${nick}`}
                  text="Audio"
                  icon={<Phone className="h-3.5 w-3.5" />}
                  spinning={pending === `audio:${uid}`}
                  disabled={busy}
                  onClick={() => handleCall(c, false)}
                />
                <CallButton
                  label={`Video call with ${nick}`}
                  text="Video"
                  icon={<Video className="h-3.5 w-3.5" />}
                  spinning={pending === `video:${uid}`}
                  disabled={busy}
                  onClick={() => handleCall(c, true)}
                />
              </div>
            );
          })}
      </div>
    </Modal>
  );
};

const CallButton = ({
  label,
  text,
  icon,
  spinning,
  disabled,
  onClick,
}: {
  label: string;
  text: string;
  icon: ReactNode;
  spinning: boolean;
  disabled: boolean;
  onClick: () => void;
}) => (
  <button
    type="button"
    aria-label={label}
    title={label}
    onClick={onClick}
    disabled={disabled}
    className="inline-flex min-h-[44px] shrink-0 items-center gap-1.5 rounded-full border border-border/60 px-3 text-xs text-foreground transition-colors hover:border-primary/50 hover:bg-primary/10 hover:text-primary disabled:cursor-not-allowed disabled:opacity-50"
  >
    {spinning ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : icon}
    {text}
  </button>
);
