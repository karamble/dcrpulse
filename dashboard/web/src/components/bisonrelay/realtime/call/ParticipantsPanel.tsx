// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Eye, EyeOff, Loader2, UserMinus, Volume2 } from 'lucide-react';
import { AuthorAvatar } from '../../AuthorAvatar';
import type { Participant } from './participants';

const status = (p: Participant): string => {
  if (p.isSelf) return `${p.muted ? 'Microphone muted' : 'Microphone open'}${p.hasVideo ? ' · camera on' : ''}`;
  if (!p.live) return 'Not in audio session';
  return p.bufferMs !== undefined ? `Jitter buffer ${p.bufferMs}ms` : 'Live';
};

// ParticipantsPanel lists everyone with their own controls: volume, whether
// their video shows here, and kicking for admins.
export const ParticipantsPanel = ({
  participants,
  videoEnabled,
  canKick,
  busyAdmin,
  onPeerGainChange,
  onToggleVideo,
  onKickPeer,
}: {
  participants: Participant[];
  videoEnabled: boolean;
  canKick: boolean;
  busyAdmin: string | null;
  onPeerGainChange: (peerID: number, gain: number) => void;
  onToggleVideo: (peerID: number) => void;
  onKickPeer: (peerID: number) => void;
}) => (
  <ul aria-label="Participants list" className="divide-y divide-border/30">
    {participants.map((p) => (
      <li
        key={p.key}
        className={`px-3 py-3 transition-opacity duration-700 ${p.departed ? 'opacity-40' : 'opacity-100'}`}
      >
        <div className="flex items-center gap-3">
          <span
            className={`rounded-full transition-shadow duration-300 ${
              p.speaking ? 'ring-2 ring-success ring-offset-2 ring-offset-card' : ''
            }`}
          >
            <AuthorAvatar uid={p.uid} nick={p.name} avatarB64={p.avatar} size="md" />
          </span>
          <div className="min-w-0 flex-1">
            <div className="truncate text-sm font-medium text-foreground">{p.name}</div>
            <div className="text-[11px] text-muted-foreground">
              {p.departed ? (
                <span className="text-warning">{p.departed} the call</span>
              ) : (
                <>
                  {status(p)}
                  {p.speaking && <span className="ml-1.5 text-success">· Speaking</span>}
                </>
              )}
            </div>
          </div>
          {!p.isSelf && videoEnabled && (p.hasVideo || p.hidden) && (
            <button
              type="button"
              onClick={() => onToggleVideo(p.peerID)}
              aria-label={`${p.hidden ? 'Show' : 'Hide'} video from ${p.name}`}
              title={p.hidden ? 'Switch their video back on' : 'Switch their video off on this device'}
              className={`inline-flex h-10 w-10 items-center justify-center rounded-full transition-colors ${
                p.hidden
                  ? 'bg-muted/40 text-muted-foreground hover:text-foreground'
                  : 'bg-primary/15 text-primary hover:bg-primary/25'
              }`}
            >
              {p.hidden ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          )}
          {!p.isSelf && canKick && (
            <button
              type="button"
              onClick={() => onKickPeer(p.peerID)}
              disabled={busyAdmin === `kick-${p.peerID}`}
              aria-label={`Kick ${p.name}`}
              title="Kick this peer from the live audio (2 hour ban)"
              className="inline-flex h-10 w-10 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive disabled:opacity-50"
            >
              {busyAdmin === `kick-${p.peerID}` ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <UserMinus className="h-4 w-4" />
              )}
            </button>
          )}
        </div>
        {!p.isSelf && (
          <label className="mt-2 flex items-center gap-2 pl-[52px] text-[11px] text-muted-foreground">
            <Volume2 className="h-3.5 w-3.5 shrink-0" />
            <input
              type="range"
              min={0}
              max={2}
              step={0.05}
              value={p.gain}
              disabled={!p.live}
              aria-label={`Volume for ${p.name}`}
              onChange={(e) => onPeerGainChange(p.peerID, Number(e.target.value))}
              className="h-6 min-w-0 flex-1 accent-primary disabled:opacity-40"
            />
            <span className="w-9 text-right tabular-nums">{Math.round(p.gain * 100)}%</span>
          </label>
        )}
      </li>
    ))}
  </ul>
);
