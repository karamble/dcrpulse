// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Check, Loader2 } from 'lucide-react';
import type { BisonrelayContact } from '../../../services/bisonrelayApi';
import { AuthorAvatar } from '../AuthorAvatar';
import { displayNick } from '../bisonrelayNick';

// ContactPicker is the Realtime dialogs' multi-select of contacts: avatar and
// name per row, rows tall enough to tap. null contacts means still loading.
export const ContactPicker = ({
  contacts,
  emptyText,
  busy,
  selected,
  onToggle,
  isDisabled,
}: {
  contacts: BisonrelayContact[] | null;
  emptyText: string;
  busy?: boolean;
  selected: Set<string>;
  onToggle: (uid: string) => void;
  isDisabled?: (uid: string) => boolean;
}) => {
  if (contacts === null) {
    return (
      <div className="flex items-center gap-2 px-3 py-4 text-xs text-muted-foreground">
        <Loader2 className="h-3 w-3 animate-spin" />
        <span>Loading contacts…</span>
      </div>
    );
  }
  if (contacts.length === 0) {
    return <p className="px-3 py-4 text-center text-xs text-muted-foreground">{emptyText}</p>;
  }
  return (
    <ul>
      {contacts.map((c) => {
        const uid = c.id?.identity ?? '';
        const nick = displayNick(c);
        const on = selected.has(uid);
        return (
          <li key={uid}>
            <button
              type="button"
              role="checkbox"
              aria-checked={on}
              aria-label={nick}
              onClick={() => onToggle(uid)}
              disabled={busy || isDisabled?.(uid)}
              className={`flex min-h-[48px] w-full items-center gap-3 rounded-xl px-3 py-1.5 text-left text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
                on ? 'bg-primary/15 text-primary' : 'text-foreground hover:bg-muted/30'
              }`}
            >
              <AuthorAvatar uid={uid} nick={nick} avatarB64={c.id?.avatar} size="sm" />
              <span className="min-w-0 flex-1 truncate">{nick}</span>
              <span
                className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full border transition-colors ${
                  on ? 'border-primary bg-primary text-primary-foreground' : 'border-border/70'
                }`}
                aria-hidden
              >
                {on && <Check className="h-3 w-3" />}
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
};
