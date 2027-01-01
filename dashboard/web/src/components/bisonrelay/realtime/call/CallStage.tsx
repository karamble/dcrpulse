// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { memo, useEffect, useState } from 'react';
import { useIsPhone } from '../../../../hooks/useIsPhone';
import type { VideoCall } from '../videoCall';
import { CornerWindow } from './CornerWindow';
import { FlipList } from './FlipList';
import { CornerPicture, ParticipantTile } from './ParticipantTile';
import { arrangeStage, splitCorner, type Participant } from './participants';

// Tile widths by how many video tiles share the stage. Phones get one column
// for one or two videos and two beyond that; wider screens a grid.
const videoWidth = (n: number) =>
  n <= 1 ? 'w-full lg:w-3/4' : n === 2 ? 'w-full sm:w-1/2' : n <= 4 ? 'w-1/2' : 'w-1/2 sm:w-1/3';
const avatarWidth = (roomy: boolean) => (roomy ? 'w-1/2 sm:w-1/3 lg:w-1/4' : 'w-1/3 sm:w-1/4 lg:w-1/6');

// CallStage is the living list of everyone in the call. Tiles with video grow
// and move to the front; when their video stops they shrink back among the
// avatars. FlipList makes both moves glide. On a phone our own picture moves
// to a corner window as soon as someone else is on video.
export const CallStage = memo(function CallStage({
  participants,
  video,
  onToggleVideo,
}: {
  participants: Participant[];
  video: VideoCall | null;
  onToggleVideo: (peerID: number) => void;
}) {
  const phone = useIsPhone();
  const [swapped, setSwapped] = useState(false);
  const all = arrangeStage(participants);
  const { listed: tiles, corner, canSwap } = phone ? splitCorner(all, swapped) : { listed: all, corner: null, canSwap: false };
  useEffect(() => {
    if (!canSwap) setSwapped(false);
  }, [canSwap]);
  const videoCount = tiles.filter((t) => t.video).length;
  // A small audio call gives each avatar a big tile; video or a crowd shrinks them.
  const roomy = videoCount === 0 && tiles.length <= 4;
  return (
    <div className="relative">
      <FlipList label="Call stage" className="-m-1 flex flex-wrap justify-center">
        {tiles.map((t) => (
          <li
            key={t.p.key}
            data-flip-key={t.p.key}
            aria-label={t.p.name}
            className={`p-1 ${t.video ? videoWidth(videoCount) : avatarWidth(roomy)}`}
          >
            <ParticipantTile
              tile={t}
              videoCount={videoCount}
              roomy={roomy}
              phone={phone}
              video={video}
              onToggleVideo={onToggleVideo}
            />
          </li>
        ))}
      </FlipList>
      {corner && video && (
        <CornerWindow speaking={corner.p.speaking} onSwap={canSwap ? () => setSwapped((s) => !s) : undefined}>
          <CornerPicture key={corner.p.key} p={corner.p} video={video} />
        </CornerWindow>
      )}
      {participants.length === 1 && (
        <p className="mt-3 text-center text-xs text-muted-foreground">
          Nobody else is here yet. Audio starts flowing as soon as another peer joins the session.
        </p>
      )}
    </div>
  );
});
