// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState } from 'react';
import type { RealtimeAudioPipeline } from './AudioPipeline';
import { VideoPipeline } from './VideoPipeline';
import { takeStartWithCamera } from './callIntent';
import type { Facing } from './videoCall';

// useCallVideo gives the call its video side once the media socket exists. A
// video call starts with the camera on; a socket rebuilt mid-call keeps the
// camera, and the side it looks from, as the user left it.
export const useCallVideo = (pipeline: RealtimeAudioPipeline | null, rv: string): VideoPipeline | null => {
  const [video, setVideo] = useState<VideoPipeline | null>(null);
  const wantCamera = useRef<boolean | null>(null);
  const side = useRef<Facing | null>(null);

  useEffect(() => {
    if (!pipeline) return undefined;
    if (wantCamera.current === null) wantCamera.current = takeStartWithCamera(rv);
    const v = new VideoPipeline(pipeline);
    v.chosenSide = side.current;
    const off = v.onChange(() => {
      const cam = v.getState().camera;
      if (cam === 'on') wantCamera.current = true;
      if (cam === 'off') wantCamera.current = false;
    });
    setVideo(v);
    if (wantCamera.current) void v.setCamera(true);
    return () => {
      off();
      side.current = v.chosenSide;
      v.stop();
      setVideo(null);
    };
  }, [pipeline, rv]);

  return video;
};
