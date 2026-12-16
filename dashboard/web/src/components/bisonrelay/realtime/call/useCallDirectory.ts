// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useMemo, useState } from 'react';
import {
  BisonrelayContact,
  BisonrelayIdentity,
  getBisonrelayContacts,
  getBisonrelayIdentity,
} from '../../../../services/bisonrelayApi';
import { displayNick } from '../../bisonrelayNick';
import type { CallDirectory, DirectoryEntry } from './participants';

// useCallDirectory loads contacts and our identity once per call view, for the
// names and avatars on tiles. A failed load only costs the avatars.
export const useCallDirectory = (): CallDirectory => {
  const [contacts, setContacts] = useState<BisonrelayContact[]>([]);
  const [me, setMe] = useState<BisonrelayIdentity | null>(null);

  useEffect(() => {
    let alive = true;
    getBisonrelayContacts()
      .then((list) => { if (alive) setContacts(list); })
      .catch(() => undefined);
    getBisonrelayIdentity()
      .then((id) => { if (alive) setMe(id); })
      .catch(() => undefined);
    return () => { alive = false; };
  }, []);

  return useMemo(() => {
    const byUID = new Map<string, DirectoryEntry>();
    for (const c of contacts) {
      const uid = c.id?.identity?.toLowerCase();
      if (uid) byUID.set(uid, { nick: displayNick(c), avatar: c.id?.avatar });
    }
    return { lookup: (uid: string) => byUID.get(uid.toLowerCase()), me };
  }, [contacts, me]);
};
