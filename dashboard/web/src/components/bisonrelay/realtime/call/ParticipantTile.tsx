// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Eye, EyeOff, MicOff, Video } from 'lucide-react';
import { AuthorAvatar } from '../../AuthorAvatar';
import type { VideoCall } from '../videoCall';
import type { Participant, StageTile } from './participants';
import { FlipButton, PeerVideo, SelfVideo } from './VideoTile';

const Avatar = ({ p, size }: { p: Participant; size: 'sm' | 'md' | 'lg' }) => (
  <span
    className={`rounded-full transition-shadow duration-300 ${
      p.speaking ? 'ring-2 ring-success ring-offset-2 ring-offset-card' : ''
    }`}
  >
    <AuthorAvatar uid={p.uid} nick={p.name} avatarB64={p.avatar} size={size} />
  </span>
);

const NameChip = ({ p }: { p: Participant }) => (
  <span className="absolute bottom-1.5 left-1.5 max-w-[calc(100%-0.75rem)] inline-flex items-center gap-1 rounded-md bg-background/75 px-2 py-0.5 text-[11px] font-medium text-foreground backdrop-blur-sm">
    {p.muted && (
      <MicOff className="h-3 w-3 shrink-0 text-warning" role="img" aria-label="Microphone muted" />
    )}
    <span className="truncate">{p.name}</span>
  </span>
);

// videoShape is the shape of a video tile. A phone gives a single picture most
// of its screen; otherwise phones square tiles up from three on.
const videoShape = (phone: boolean, videoCount: number) => {
  if (phone && videoCount === 1) return 'w-full aspect-[3/4] min-h-56 max-h-[calc(100dvh-13rem)]';
  if (phone && videoCount === 2) return 'aspect-[4/3]';
  return videoCount >= 3 ? 'aspect-square sm:aspect-video' : 'aspect-video';
};

// CornerPicture is what the corner window of a phone shows: us or, swapped, them.
export const CornerPicture = ({ p, video }: { p: Participant; video: VideoCall }) => {
  const fallback = (
    <span className="absolute inset-0 flex items-center justify-center">
      <Avatar p={p} size="md" />
    </span>
  );
  return p.isSelf ? (
    <>
      <SelfVideo video={video} fallback={fallback} />
      <FlipButton video={video} />
    </>
  ) : (
    <PeerVideo video={video} peerID={p.peerID} label={`Video from ${p.name}`} fill fallback={fallback} />
  );
};

// ParticipantTile draws one stage entry: the live picture when the stage gave
// it a video slot, otherwise the avatar with whatever state is worth a glance.
export const ParticipantTile = ({
  tile,
  videoCount,
  roomy,
  phone,
  video,
  onToggleVideo,
}: {
  tile: StageTile;
  // videoCount is how many video tiles share the stage. roomy: avatar tiles
  // are drawn large.
  videoCount: number;
  roomy: boolean;
  phone: boolean;
  video: VideoCall | null;
  onToggleVideo: (peerID: number) => void;
}) => {
  const { p } = tile;
  const centered = (
    <span className="absolute inset-0 flex items-center justify-center">
      <Avatar p={p} size="lg" />
    </span>
  );

  if (tile.video && video) {
    const large = phone && videoCount === 1;
    return (
      <div
        className={`group relative ${videoShape(phone, videoCount)} overflow-hidden rounded-xl border border-border/50 bg-background transition-shadow duration-300 ${
          p.speaking ? 'ring-2 ring-success' : ''
        }`}
      >
        {p.isSelf ? (
          <SelfVideo video={video} whole={large} fallback={centered} />
        ) : (
          <PeerVideo video={video} peerID={p.peerID} label={`Video from ${p.name}`} backdrop={large} fallback={centered} />
        )}
        <NameChip p={p} />
        {p.isSelf && <FlipButton video={video} />}
        {!p.isSelf && (
          <button
            type="button"
            onClick={() => onToggleVideo(p.peerID)}
            aria-label={`Hide video from ${p.name}`}
            title="Switch their video off on this device"
            className="absolute right-1.5 top-1.5 inline-flex h-9 w-9 items-center justify-center rounded-full bg-background/75 text-foreground backdrop-blur-sm transition-opacity hover:bg-background sm:opacity-0 sm:group-hover:opacity-100 sm:focus-visible:opacity-100"
          >
            <EyeOff className="h-4 w-4" />
          </button>
        )}
      </div>
    );
  }

  return (
    <div
      className={`relative flex aspect-square sm:aspect-[4/3] flex-col items-center justify-center gap-1.5 overflow-hidden rounded-xl border border-border/50 bg-card/60 p-2 text-center transition-opacity duration-700 ${
        p.departed ? 'opacity-40' : 'opacity-100'
      }`}
    >
      <Avatar p={p} size={roomy ? 'lg' : 'md'} />
      <span className={`max-w-full truncate font-medium text-foreground ${roomy ? 'text-sm' : 'text-xs'}`}>
        {p.name}
      </span>
      <TileStatus tile={tile} canToggle={!!video} onToggleVideo={onToggleVideo} />
      {p.muted && (
        <MicOff
          className="absolute right-2 top-2 h-3.5 w-3.5 text-warning"
          role="img"
          aria-label="Microphone muted"
        />
      )}
    </div>
  );
};

const TileStatus = ({
  tile,
  canToggle,
  onToggleVideo,
}: {
  tile: StageTile;
  canToggle: boolean;
  onToggleVideo: (peerID: number) => void;
}) => {
  const { p } = tile;
  if (p.departed) {
    return <span className="text-[10px] text-warning">{p.departed} the call</span>;
  }
  if (p.hidden && canToggle) {
    return (
      <button
        type="button"
        onClick={() => onToggleVideo(p.peerID)}
        aria-label={`Show video from ${p.name}`}
        title="Switch their video back on"
        className="inline-flex min-h-[28px] items-center gap-1 rounded-full border border-border/60 px-2 text-[10px] text-muted-foreground hover:bg-muted/30 hover:text-foreground"
      >
        <Eye className="h-3 w-3" /> Video off
      </button>
    );
  }
  if (tile.overflow) {
    return (
      <span
        title="Sending video; only nine video tiles fit on the stage"
        className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-[10px] text-primary"
      >
        <Video className="h-3 w-3" /> Video
      </span>
    );
  }
  if (!p.isSelf && !p.live) {
    return <span className="text-[10px] text-muted-foreground">Not in audio</span>;
  }
  return null;
};
