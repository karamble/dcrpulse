// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useSyncExternalStore } from 'react';

// CameraState is the local camera as the call view shows it.
export type CameraState = 'off' | 'starting' | 'on' | 'denied' | 'error';

// Facing is the side of the device a camera looks from.
export type Facing = 'user' | 'environment';

export interface VideoCallState {
  camera: CameraState;
  cameraError: string | null;
  // localStream feeds the self-view; null while the camera is off.
  localStream: MediaStream | null;
  facing: Facing;
  // canFlip: there is a second camera; flipping: changing over to it now.
  canFlip: boolean;
  flipping: boolean;
  // videoPeers are the peers whose video arrived within the last few
  // seconds, i.e. the ones that get a large tile.
  videoPeers: number[];
}

// VideoCall is the in-call video the call view works with. The pipeline
// implements it; createFakeVideoCall stands in for it in UI tests.
export interface VideoCall {
  getState(): VideoCallState;
  // onChange fires whenever getState() would return something different.
  onChange(cb: () => void): () => void;
  setCamera(on: boolean): Promise<void>;
  // flipCamera changes between the front and the back camera.
  flipCamera(): Promise<void>;
  // subscribe hands each decoded frame of a peer to draw. The frame is
  // closed right after draw returns, so draw must paint it at once.
  subscribe(peerID: number, draw: (frame: VideoFrame) => void): () => void;
  // setPeerVisible stops decoding a peer the user switched off; switched
  // on again, their picture returns with the next keyframe.
  setPeerVisible(peerID: number, visible: boolean): void;
}

export const OFF_STATE: VideoCallState = {
  camera: 'off',
  cameraError: null,
  localStream: null,
  facing: 'user',
  canFlip: false,
  flipping: false,
  videoPeers: [],
};

// useVideoCall follows a VideoCall's state; a null call reads as camera off.
export const useVideoCall = (call: VideoCall | null): VideoCallState =>
  useSyncExternalStore(
    (cb) => (call ? call.onChange(cb) : () => undefined),
    () => (call ? call.getState() : OFF_STATE),
  );

// createFakeVideoCall is a VideoCall without camera or network, for tests and
// for building the call view before the real pipeline is wired in.
export const createFakeVideoCall = () => {
  let state: VideoCallState = OFF_STATE;
  const listeners = new Set<() => void>();
  const visible = new Map<number, boolean>();
  const set = (next: Partial<VideoCallState>) => {
    state = { ...state, ...next };
    listeners.forEach((fn) => fn());
  };
  const call: VideoCall = {
    getState: () => state,
    onChange: (cb) => {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    setCamera: async (on) => set({ camera: on ? 'on' : 'off' }),
    flipCamera: async () => set({ facing: state.facing === 'user' ? 'environment' : 'user' }),
    subscribe: () => () => undefined,
    setPeerVisible: (peerID, v) => {
      visible.set(peerID, v);
    },
  };
  return {
    call,
    // Test helpers: show or drop a peer's video, and read what the UI asked.
    setVideoPeers: (peers: number[]) => set({ videoPeers: peers }),
    setCameraState: (camera: CameraState, cameraError: string | null = null) => set({ camera, cameraError }),
    setCameras: (next: Partial<Pick<VideoCallState, 'canFlip' | 'flipping' | 'facing'>>) => set(next),
    isVisible: (peerID: number) => visible.get(peerID) ?? true,
  };
};
