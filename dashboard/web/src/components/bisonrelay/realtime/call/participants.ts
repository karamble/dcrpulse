// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { BisonrelayIdentity, RTDTSession } from '../../../../services/bisonrelayApi';
import { isOwner } from '../callPhase';
import { shorten } from '../../../../utils/text';

// At most this many participants get a large video tile; the rest stay small.
export const MAX_VIDEO_TILES = 9;

export interface DirectoryEntry {
  nick: string;
  avatar?: string;
}

export interface CallDirectory {
  lookup: (uid: string) => DirectoryEntry | undefined;
  me: BisonrelayIdentity | null;
}

export interface Participant {
  key: string;
  peerID: number;
  uid: string;
  name: string;
  avatar?: string;
  isSelf: boolean;
  live: boolean;
  speaking: boolean;
  muted: boolean;
  departed?: string;
  // hasVideo: their frames are arriving (or our camera is on); hidden: the
  // user switched their video off here.
  hasVideo: boolean;
  hidden: boolean;
  bufferMs?: number;
  gain: number;
}

export interface ParticipantInput {
  session: RTDTSession | null;
  livePeerIDs: number[];
  speakingMap: Record<number, boolean>;
  bufferDepthMap: Record<number, number>;
  peerGains: Record<number, number>;
  departed: Record<number, string>;
  gone: number[];
  videoPeers: number[];
  hidden: ReadonlySet<number>;
  selfVideo: boolean;
  selfMuted: boolean;
  selfLive: boolean;
  peerLabel: (peerID: number) => string;
  directory: CallDirectory;
}

// buildParticipants lists us first, then every remote peer known from the
// session, the audio pipeline or the video pipeline, minus those already gone.
export const buildParticipants = (input: ParticipantInput): Participant[] => {
  const { session, directory } = input;
  const local = session?.local_peer_id ?? 0;
  const selfUID =
    session?.members.find((m) => m.peer_id === local)?.uid || directory.me?.identity || '';
  const self: Participant = {
    key: 'self',
    peerID: local,
    uid: selfUID,
    name: 'You',
    avatar: directory.me?.avatar || directory.lookup(selfUID)?.avatar,
    isSelf: true,
    live: input.selfLive,
    speaking: false,
    muted: input.selfMuted,
    hasVideo: input.selfVideo,
    hidden: false,
    gain: 1,
  };

  const ids = new Set<number>();
  for (const pub of session?.publishers ?? []) ids.add(pub.peer_id);
  for (const id of input.livePeerIDs) ids.add(id);
  for (const id of input.videoPeers) ids.add(id);
  ids.delete(local);
  for (const id of input.gone) ids.delete(id);

  const remote = Array.from(ids)
    .sort((a, b) => a - b)
    .map((peerID): Participant => {
      const uid =
        session?.publishers.find((p) => p.peer_id === peerID)?.uid ||
        session?.members.find((m) => m.peer_id === peerID)?.uid ||
        '';
      const departed = input.departed[peerID];
      return {
        key: `peer-${peerID}`,
        peerID,
        uid,
        name: input.peerLabel(peerID),
        avatar: uid ? directory.lookup(uid)?.avatar : undefined,
        isSelf: false,
        live: !departed && input.livePeerIDs.includes(peerID),
        speaking: !departed && !!input.speakingMap[peerID],
        muted: false,
        departed,
        hasVideo: input.videoPeers.includes(peerID),
        hidden: input.hidden.has(peerID),
        bufferMs: input.bufferDepthMap[peerID],
        gain: input.peerGains[peerID] ?? 1.0,
      };
    });
  return [self, ...remote];
};

export interface StageTile {
  p: Participant;
  // video: drawn as a large video tile; overflow: sends video but is past the cap.
  video: boolean;
  overflow: boolean;
}

const showsVideo = (p: Participant) => p.hasVideo && !p.hidden && !p.departed;

// arrangeStage is the living list: participants with video first, the rest
// after them, each group in the order buildParticipants gave.
export const arrangeStage = (ps: Participant[]): StageTile[] => {
  const withVideo = ps.filter(showsVideo);
  const rest = ps.filter((p) => !showsVideo(p));
  return [
    ...withVideo.map((p, i) => ({ p, video: i < MAX_VIDEO_TILES, overflow: i >= MAX_VIDEO_TILES })),
    ...rest.map((p) => ({ p, video: false, overflow: false })),
  ];
};

// splitCorner takes the tile out of the list that a phone shows in its corner
// window: our own picture once someone else is on video, or theirs when
// swapped. Swapping needs exactly one other picture.
export const splitCorner = (tiles: StageTile[], swapped: boolean) => {
  const own = tiles.find((t) => t.video && t.p.isSelf);
  const others = tiles.filter((t) => t.video && !t.p.isSelf);
  if (!own || others.length === 0) return { listed: tiles, corner: null, canSwap: false };
  const canSwap = others.length === 1;
  const corner = canSwap && swapped ? others[0] : own;
  return { listed: tiles.filter((t) => t !== corner), corner, canSwap };
};

export interface CallPeer {
  uid: string;
  name: string;
  avatar?: string;
}

// otherParty is who an instant call is with: the callee when we placed it, the
// caller when we answered. Rooms have no single other party.
export const otherParty = (
  s: RTDTSession | null,
  directory: CallDirectory,
  fallbackName?: string | null,
): CallPeer | null => {
  if (!s || !s.is_instant) return null;
  const uid = isOwner(s) ? s.members.find((m) => m.uid !== s.owner)?.uid : s.owner;
  if (!uid) return fallbackName ? { uid: '', name: fallbackName } : null;
  const entry = directory.lookup(uid);
  const alias = s.publishers.find((p) => p.uid === uid)?.alias;
  return {
    uid,
    name: entry?.nick || alias || fallbackName || `${shorten(uid)}`,
    avatar: entry?.avatar,
  };
};
