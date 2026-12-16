// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useState } from 'react';
import { Loader2, Phone, PhoneCall, Plus, Radio, Users } from 'lucide-react';
import { RTDTSession, joinRTDTSession, listRTDTSessions } from '../../../services/bisonrelayApi';
import { apiError } from '../../../utils/apiError';
import { AuthorAvatar } from '../AuthorAvatar';
import { useBisonrelayLive } from '../BisonrelayLiveProvider';
import { callPhase, hasOwnerKey, isOwner } from './callPhase';
import { otherParty, type CallDirectory } from './call/participants';
import { useCallDirectory } from './call/useCallDirectory';
import { InstantCallModal } from './InstantCallModal';
import { NewRoomModal } from './NewRoomModal';
import { btn, IconCircle } from './ui';
import { Alert } from '../../common/Alert';
import { shorten } from '../../../utils/text';

// RoomList is the tab's landing page: start a call or a room, and every
// session Bison Relay knows about, grouped by what the user can do with it.
export const RoomList = ({ onOpen }: { onOpen: (rv: string) => void }) => {
  const [sessions, setSessions] = useState<RTDTSession[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [showInstant, setShowInstant] = useState(false);
  const [showNewRoom, setShowNewRoom] = useState(false);
  const { addListener } = useBisonrelayLive();
  const directory = useCallDirectory();

  const reload = useCallback(async () => {
    try {
      setSessions(await listRTDTSessions());
      setErr(null);
    } catch (e: any) {
      setErr(apiError(e, 'Could not list sessions'));
    }
  }, []);

  useEffect(() => {
    reload();
    return addListener((evt) => {
      if (!evt.type.startsWith('rtdt-')) return;
      // Round-trip samples and chat messages arrive constantly during a call
      // and change nothing about the room list; refetching on them would put
      // the list under steady load for no reason.
      if (evt.type === 'rtdt-rtt' || evt.type === 'rtdt-chat') return;
      reload();
    });
  }, [addListener, reload]);

  const handleJoin = async (rv: string) => {
    if (busy) return;
    setBusy(true);
    try {
      await joinRTDTSession(rv);
      onOpen(rv);
    } catch (e: any) {
      setErr(apiError(e, 'Join failed'));
    } finally {
      setBusy(false);
    }
  };

  // Live sessions first, as bruig does; the rest by what they are to us.
  const live = sessions?.filter((s) => s.live) ?? [];
  const idle = sessions?.filter((s) => !s.live) ?? [];
  const sections: { title: string; items: RTDTSession[] }[] = [
    { title: 'Active calls', items: live },
    { title: 'Your rooms', items: idle.filter((s) => !s.is_instant && isOwner(s)) },
    { title: 'Joined rooms', items: idle.filter((s) => !s.is_instant && !isOwner(s)) },
    { title: 'Instant calls', items: idle.filter((s) => s.is_instant) },
  ];
  const empty = sessions !== null && sessions.length === 0;

  return (
    <div className="space-y-5">
      <Hero
        empty={empty && !err}
        onStartCall={() => setShowInstant(true)}
        onNewRoom={() => setShowNewRoom(true)}
      />
      {err && <Alert tone="error" className="break-words">{err}</Alert>}
      {sessions === null && !err && <LoadingRows />}
      {sections.map(
        (sec) =>
          sec.items.length > 0 && (
            <SessionSection
              key={sec.title}
              title={sec.title}
              items={sec.items}
              directory={directory}
              onOpen={onOpen}
              onJoin={handleJoin}
              busy={busy}
            />
          ),
      )}
      {showInstant && (
        <InstantCallModal
          onClose={() => setShowInstant(false)}
          onJoined={(rv) => {
            setShowInstant(false);
            onOpen(rv);
          }}
        />
      )}
      {showNewRoom && (
        <NewRoomModal
          onClose={() => setShowNewRoom(false)}
          onJoined={(rv) => {
            setShowNewRoom(false);
            onOpen(rv);
          }}
        />
      )}
    </div>
  );
};

// Hero holds the two ways to start; with nothing listed it is the empty state.
const Hero = ({
  empty,
  onStartCall,
  onNewRoom,
}: {
  empty: boolean;
  onStartCall: () => void;
  onNewRoom: () => void;
}) => {
  const actions = (
    <div className="grid grid-cols-2 gap-2 sm:flex">
      <button type="button" onClick={onStartCall} className={btn.primary}>
        <Phone className="h-4 w-4" /> Start a call
      </button>
      <button type="button" onClick={onNewRoom} className={btn.secondary}>
        <Plus className="h-4 w-4" /> New room
      </button>
    </div>
  );
  if (empty) {
    return (
      <div className="rounded-2xl bg-gradient-card border border-border/50 px-5 py-10 sm:py-14 flex flex-col items-center text-center gap-4">
        <IconCircle size="lg">
          <PhoneCall className="h-7 w-7" />
        </IconCircle>
        <div className="space-y-1.5 max-w-md">
          <h3 className="text-lg font-semibold">No calls yet</h3>
          <p className="text-sm text-muted-foreground">
            Call a contact one to one, with audio or video, or open a group room
            for up to 32 people. Calls and invitations you receive show up here.
          </p>
        </div>
        {actions}
      </div>
    );
  }
  return (
    <div className="rounded-2xl bg-gradient-card border border-border/50 p-4 sm:p-5 flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
      <div className="flex items-center gap-3 min-w-0">
        <IconCircle>
          <Radio className="h-5 w-5" />
        </IconCircle>
        <div className="min-w-0">
          <h3 className="text-base font-semibold">Realtime calls</h3>
          <p className="text-xs text-muted-foreground">
            One to one calls with audio or video, and group rooms for up to 32 people.
          </p>
        </div>
      </div>
      {actions}
    </div>
  );
};

const LoadingRows = () => (
  <div className="space-y-2" aria-busy="true">
    <span className="sr-only">Loading sessions…</span>
    {[0, 1, 2].map((i) => (
      <div key={i} className="h-[68px] rounded-2xl border border-border/40 bg-card/40 animate-pulse" />
    ))}
  </div>
);

const SessionSection = ({
  title,
  items,
  directory,
  onOpen,
  onJoin,
  busy,
}: {
  title: string;
  items: RTDTSession[];
  directory: CallDirectory;
  onOpen: (rv: string) => void;
  onJoin: (rv: string) => void;
  busy: boolean;
}) => (
  <section className="space-y-2">
    <h4 className="flex items-center gap-2 px-1 text-xs font-medium text-muted-foreground">
      {title}
      <span className="rounded-full bg-muted/40 px-1.5 text-[10px] tabular-nums">{items.length}</span>
    </h4>
    <ul className="rounded-2xl bg-gradient-card border border-border/50 overflow-hidden divide-y divide-border/30">
      {items.map((s) => (
        <SessionRow key={s.rv} s={s} directory={directory} onOpen={onOpen} onJoin={onJoin} busy={busy} />
      ))}
    </ul>
  </section>
);

// MemberStack shows a room's first members as overlapping avatars.
const MemberStack = ({ s, directory }: { s: RTDTSession; directory: CallDirectory }) => {
  const shown = s.members.slice(0, 3);
  const nameOf = (uid: string) =>
    directory.lookup(uid)?.nick || s.publishers.find((p) => p.uid === uid)?.alias || uid.slice(0, 8);
  if (shown.length === 0) {
    return (
      <IconCircle size="sm">
        <Users className="h-5 w-5" />
      </IconCircle>
    );
  }
  return (
    <span className="flex shrink-0 -space-x-3">
      {shown.map((m) => (
        <span key={m.uid} className="rounded-full ring-2 ring-card">
          <AuthorAvatar
            uid={m.uid}
            nick={nameOf(m.uid)}
            avatarB64={m.uid === directory.me?.identity ? directory.me?.avatar : directory.lookup(m.uid)?.avatar}
            size="sm"
          />
        </span>
      ))}
    </span>
  );
};

const SessionRow = ({
  s,
  directory,
  onOpen,
  onJoin,
  busy,
}: {
  s: RTDTSession;
  directory: CallDirectory;
  onOpen: (rv: string) => void;
  onJoin: (rv: string) => void;
  busy: boolean;
}) => {
  const peer = otherParty(s, directory);
  const owned = isOwner(s);
  const host = owned
    ? 'Your room'
    : `Hosted by ${directory.lookup(s.owner)?.nick || s.publishers.find((p) => p.uid === s.owner)?.alias || `${shorten(s.owner)}`}`;
  const title = s.is_instant
    ? peer
      ? `Call with ${peer.name}`
      : s.description || 'Instant call'
    : s.description || 'Untitled room';
  const phase = callPhase(s);
  const meta = s.is_instant
    ? phase === 'live'
      ? 'In the call now'
      : phase === 'ringing'
        ? 'Ringing'
        : 'Connecting'
    : `${host} · ${s.members.length} of ${s.size} seats`;
  const keyed = hasOwnerKey(s);

  return (
    <li className="flex items-center gap-3 px-3 py-3 sm:px-4" title={s.rv}>
      {peer ? (
        <AuthorAvatar uid={peer.uid} nick={peer.name} avatarB64={peer.avatar} size="md" />
      ) : (
        <MemberStack s={s} directory={directory} />
      )}
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2 min-w-0">
          <span className="truncate text-sm font-medium text-foreground">{title}</span>
          {s.live && (
            <span className="shrink-0 inline-flex items-center gap-1 rounded-full bg-success/15 px-2 py-0.5 text-[10px] font-medium text-success">
              <span className="h-1.5 w-1.5 rounded-full bg-success animate-pulse" aria-hidden /> Live
            </span>
          )}
        </div>
        <div className="mt-0.5 truncate text-[11px] text-muted-foreground">{meta}</div>
      </div>
      {s.live ? (
        <button type="button" onClick={() => onOpen(s.rv)} className={`${btn.primary} shrink-0`}>
          <Phone className="h-4 w-4" /> Open
        </button>
      ) : (
        <button
          type="button"
          onClick={() => onJoin(s.rv)}
          disabled={busy || !keyed}
          title={keyed ? undefined : 'Waiting for the room owner\'s keys; joining now would mute them'}
          className={`${btn.secondary} shrink-0`}
        >
          {keyed ? <Phone className="h-4 w-4" /> : <Loader2 className="h-4 w-4 animate-spin" />}
          {keyed ? 'Join' : 'Waiting…'}
        </button>
      )}
    </li>
  );
};
