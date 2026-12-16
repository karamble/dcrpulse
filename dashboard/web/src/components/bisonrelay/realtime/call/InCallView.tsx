// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Phone } from 'lucide-react';
import type { RTDTSession } from '../../../../services/bisonrelayApi';
import { useVideoCall, type VideoCall } from '../videoCall';

import { RTDTChatPanel } from './CallChat';
import { CallControlBar, type CallPanelView } from './CallControlBar';
import { CallDetailsDrawer, type CallStats } from './CallDetailsDrawer';
import { CallPanel } from './CallPanel';
import { CallStage } from './CallStage';
import { ParticipantsPanel } from './ParticipantsPanel';
import { buildParticipants, otherParty, type CallDirectory } from './participants';
import { Alert } from '../../../common/Alert';

// usePeerVisibility holds the peers whose video the user switched off here and
// tells the video call; a new VideoCall gets the same peers switched off.
const usePeerVisibility = (video: VideoCall | null) => {
  const [hidden, setHidden] = useState<ReadonlySet<number>>(() => new Set());
  const hiddenRef = useRef(hidden);
  hiddenRef.current = hidden;

  useEffect(() => {
    if (!video) return;
    hiddenRef.current.forEach((id) => video.setPeerVisible(id, false));
  }, [video]);

  const toggle = useCallback(
    (peerID: number) => {
      if (!video) return;
      const show = hiddenRef.current.has(peerID);
      video.setPeerVisible(peerID, show);
      setHidden((prev) => {
        const next = new Set(prev);
        if (show) next.delete(peerID);
        else next.add(peerID);
        return next;
      });
    },
    [video],
  );
  return { hidden, toggle };
};

const CallTimer = () => {
  const [start] = useState(() => Date.now());
  const [now, setNow] = useState(start);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);
  const total = Math.floor((now - start) / 1000);
  const h = Math.floor(total / 3600);
  const mm = String(Math.floor((total % 3600) / 60)).padStart(h ? 2 : 1, '0');
  const ss = String(total % 60).padStart(2, '0');
  return (
    <span className="text-xs font-normal tabular-nums text-muted-foreground">
      {h ? `${h}:` : ''}
      {mm}:{ss}
    </span>
  );
};

const PANEL_TITLE: Record<CallPanelView, string> = {
  people: 'Participants',
  chat: 'Call chat',
  details: 'Call details',
};

export interface InCallViewProps {
  rv: string;
  session: RTDTSession | null;
  connected: boolean;
  reconnecting: { attempt: number; nextMs: number } | null;
  err: string | null;
  sendErr: string | null;
  onDismissSendErr: () => void;
  muted: boolean;
  onToggleMute: () => void;
  video: VideoCall | null;
  livePeerIDs: number[];
  speakingMap: Record<number, boolean>;
  bufferDepthMap: Record<number, number>;
  peerGains: Record<number, number>;
  departed: Record<number, string>;
  gone: number[];
  directory: CallDirectory;
  peerLabel: (peerID: number) => string;
  onPeerGainChange: (peerID: number, gain: number) => void;
  onKickPeer: (peerID: number) => void;
  busyAdmin: string | null;
  onInvite: () => void;
  onRotateCookies: () => void;
  onDissolve: () => void;
  onLeave: () => void;
  stats: CallStats;
  // dialogOpen: a dialog is up, so the phone control bar steps aside.
  dialogOpen?: boolean;
}

// InCallView is the live call: who is in it on the stage, the controls, and a
// panel for participants, chat or details. All call state comes from
// ActiveCallView; this only holds what the screen shows.
export const InCallView = (props: InCallViewProps) => {
  const { rv, session, video, directory, peerLabel } = props;
  const videoState = useVideoCall(video);
  const { hidden, toggle: toggleVideo } = usePeerVisibility(video);
  const [panel, setPanel] = useState<CallPanelView | null>(null);
  const [unread, setUnread] = useState(0);
  const panelRef = useRef(panel);
  panelRef.current = panel;

  const participants = useMemo(
    () =>
      buildParticipants({
        session,
        livePeerIDs: props.livePeerIDs,
        speakingMap: props.speakingMap,
        bufferDepthMap: props.bufferDepthMap,
        peerGains: props.peerGains,
        departed: props.departed,
        gone: props.gone,
        videoPeers: videoState.videoPeers,
        hidden,
        selfVideo: videoState.camera === 'on',
        selfMuted: props.muted,
        selfLive: props.connected,
        peerLabel,
        directory,
      }),
    [
      session,
      props.livePeerIDs,
      props.speakingMap,
      props.bufferDepthMap,
      props.peerGains,
      props.departed,
      props.gone,
      videoState.videoPeers,
      videoState.camera,
      hidden,
      props.muted,
      props.connected,
      peerLabel,
      directory,
    ],
  );

  const togglePanel = useCallback((view: CallPanelView) => {
    setPanel((cur) => (cur === view ? null : view));
    if (view === 'chat') setUnread(0);
  }, []);
  const closePanel = useCallback(() => setPanel(null), []);
  const onIncomingChat = useCallback(() => {
    if (panelRef.current !== 'chat') setUnread((n) => n + 1);
  }, []);

  const connection = props.connected
    ? 'Connected'
    : props.reconnecting
      ? `Reconnecting (try ${props.reconnecting.attempt})…`
      : 'Connecting…';
  const tone = props.connected
    ? 'border-success/40 text-success bg-success/10'
    : props.reconnecting
      ? 'border-destructive/40 text-destructive bg-destructive/10'
      : 'border-warning/40 text-warning bg-warning/10';
  const present = participants.filter((p) => !p.departed).length;
  const peer = otherParty(session, directory);
  const subtitle = [
    peer ? `with ${peer.name}` : session?.description || null,
    `${present} in call`,
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <div className="space-y-3 pb-28 md:pb-0">
      <div className="rounded-2xl bg-gradient-card border border-border/50 px-4 py-3 flex items-center justify-between gap-3">
        <div className="min-w-0">
          <h3 className="text-base font-semibold flex items-center gap-2">
            <Phone className="h-4 w-4 text-primary" /> In call <CallTimer />
          </h3>
          <p className="mt-0.5 truncate text-[11px] text-muted-foreground">{subtitle}</p>
        </div>
        <span
          role="status"
          className={`shrink-0 inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs ${tone}`}
        >
          {connection}
        </span>
      </div>

      {props.err && <Alert tone="error" className="break-words">{props.err}</Alert>}
      {props.sendErr && (
        <Alert
          tone="warning"
          size="sm"
          action={
            <button
              type="button"
              onClick={props.onDismissSendErr}
              className="shrink-0 text-warning/80 hover:text-warning"
            >
              Dismiss
            </button>
          }
        >
          RTDT send error: {props.sendErr}
        </Alert>
      )}

      <div className="flex items-start gap-3">
        <section className="min-w-0 flex-1 rounded-2xl bg-gradient-card border border-border/50 p-2 sm:p-3">
          <CallStage
            participants={participants}
            video={video}
            localStream={videoState.localStream}
            onToggleVideo={toggleVideo}
          />
        </section>
        <CallPanel open={panel !== null} title={PANEL_TITLE[panel ?? 'people']} onClose={closePanel}>
          {panel === 'people' && (
            <ParticipantsPanel
              participants={participants}
              videoEnabled={!!video}
              canKick={!!session?.is_admin}
              busyAdmin={props.busyAdmin}
              onPeerGainChange={props.onPeerGainChange}
              onToggleVideo={toggleVideo}
              onKickPeer={props.onKickPeer}
            />
          )}
          <div className={panel === 'chat' ? '' : 'hidden'}>
            <RTDTChatPanel
              rv={rv}
              peerLabel={peerLabel}
              active={panel === 'chat'}
              onIncoming={onIncomingChat}
            />
          </div>
          {panel === 'details' && (
            <CallDetailsDrawer rv={rv} session={session} connection={connection} stats={props.stats} />
          )}
        </CallPanel>
      </div>

      <CallControlBar
        muted={props.muted}
        micReady={props.connected}
        onToggleMute={props.onToggleMute}
        video={video}
        panel={panel}
        onTogglePanel={togglePanel}
        participantCount={present}
        unreadChat={unread}
        isAdmin={!!session?.is_admin}
        busyAdmin={props.busyAdmin}
        onInvite={props.onInvite}
        onRotateCookies={props.onRotateCookies}
        onDissolve={props.onDissolve}
        onLeave={props.onLeave}
        concealed={props.dialogOpen}
      />
    </div>
  );
};
