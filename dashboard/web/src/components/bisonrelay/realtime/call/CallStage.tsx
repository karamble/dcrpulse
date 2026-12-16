// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { memo } from 'react';
import type { VideoCall } from '../videoCall';
import { FlipList } from './FlipList';
import { ParticipantTile } from './ParticipantTile';
import { arrangeStage, type Participant } from './participants';

// Tile widths by how many video tiles share the stage. Phones get one column
// for one or two videos and two beyond that; wider screens a grid.
const videoWidth = (n: number) =>
  n <= 1 ? 'w-full lg:w-3/4' : n === 2 ? 'w-full sm:w-1/2' : n <= 4 ? 'w-1/2' : 'w-1/2 sm:w-1/3';
const avatarWidth = (roomy: boolean) => (roomy ? 'w-1/2 sm:w-1/3 lg:w-1/4' : 'w-1/3 sm:w-1/4 lg:w-1/6');

// CallStage is the living list of everyone in the call. Tiles with video grow
// and move to the front; when their video stops they shrink back among the
// avatars. FlipList makes both moves glide.
export const CallStage = memo(function CallStage({
  participants,
  video,
  localStream,
  onToggleVideo,
}: {
  participants: Participant[];
  video: VideoCall | null;
  localStream: MediaStream | null;
  onToggleVideo: (peerID: number) => void;
}) {
  const tiles = arrangeStage(participants);
  const videoCount = tiles.filter((t) => t.video).length;
  // A small audio call gives each avatar a big tile; video or a crowd shrinks them.
  const roomy = videoCount === 0 && tiles.length <= 4;
  return (
    <>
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
              video={video}
              localStream={localStream}
              onToggleVideo={onToggleVideo}
            />
          </li>
        ))}
      </FlipList>
      {participants.length === 1 && (
        <p className="mt-3 text-center text-xs text-muted-foreground">
          Nobody else is here yet. Audio starts flowing as soon as another peer joins the session.
        </p>
      )}
    </>
  );
});
