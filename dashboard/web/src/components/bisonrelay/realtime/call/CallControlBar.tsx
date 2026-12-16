// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState, type ReactNode } from 'react';
import {
  Info,
  Loader2,
  MessageSquare,
  Mic,
  MicOff,
  MoreHorizontal,
  PhoneOff,
  RefreshCw,
  Trash2,
  UserPlus,
  Users,
  Video,
  VideoOff,
} from 'lucide-react';
import { useVideoCall, type CameraState, type VideoCall, type VideoCallState } from '../videoCall';

export type CallPanelView = 'people' | 'chat' | 'details';

const round =
  'relative inline-flex h-11 w-11 shrink-0 sm:h-12 sm:w-12 items-center justify-center rounded-full transition-colors disabled:cursor-not-allowed disabled:opacity-50';
const neutral = 'bg-muted/40 text-foreground hover:bg-muted/60';

const Badge = ({ children }: { children: ReactNode }) => (
  <span className="absolute -right-0.5 -top-0.5 min-w-[18px] rounded-full bg-primary px-1 text-center text-[10px] font-semibold leading-[18px] text-primary-foreground">
    {children}
  </span>
);

const CAMERA: Record<CameraState, { label: string; title: string }> = {
  off: { label: 'Camera off', title: 'Turn the camera on' },
  starting: { label: 'Starting camera', title: 'Starting the camera…' },
  on: { label: 'Camera on', title: 'Turn the camera off' },
  denied: { label: 'Camera blocked', title: 'Camera access was denied; try again' },
  error: { label: 'Camera failed', title: 'The camera did not start; try again' },
};

// cameraNote is the short reason shown while the camera is blocked or failed.
const cameraNote = (s: VideoCallState): string | null => {
  if (s.camera === 'denied') return 'Camera blocked. Allow camera access for this site in the browser, then try again.';
  if (s.camera === 'error') return `Camera failed: ${s.cameraError || 'it could not be started'}.`;
  return null;
};

// CameraButton turns the camera off when it is on; off, blocked and failed all
// mean "try to turn it on".
const CameraButton = ({ video, state }: { video: VideoCall | null; state: VideoCallState }) => {
  const c = CAMERA[state.camera];
  const failed = state.camera === 'denied' || state.camera === 'error';
  const tone =
    state.camera === 'on'
      ? 'bg-primary/20 text-primary hover:bg-primary/30'
      : failed
        ? 'bg-destructive/15 text-destructive hover:bg-destructive/25'
        : neutral;
  return (
    <button
      type="button"
      aria-label={c.label}
      aria-pressed={state.camera === 'on'}
      title={video ? c.title : 'Video is not available in this call yet'}
      disabled={!video || state.camera === 'starting'}
      onClick={() => void video?.setCamera(state.camera !== 'on').catch(() => undefined)}
      className={`${round} ${tone}`}
    >
      {state.camera === 'starting' ? (
        <Loader2 className="h-5 w-5 animate-spin" />
      ) : state.camera === 'on' ? (
        <Video className="h-5 w-5" />
      ) : (
        <VideoOff className="h-5 w-5" />
      )}
    </button>
  );
};

const MenuItem = ({
  icon,
  children,
  onClick,
  disabled,
  title,
  danger,
}: {
  icon: ReactNode;
  children: ReactNode;
  onClick: () => void;
  disabled?: boolean;
  title?: string;
  danger?: boolean;
}) => (
  <button
    type="button"
    onClick={onClick}
    disabled={disabled}
    title={title}
    className={`flex min-h-[44px] w-full items-center gap-2.5 rounded-lg px-3 text-left text-sm transition-colors hover:bg-muted/40 disabled:opacity-50 ${
      danger ? 'text-destructive' : 'text-foreground'
    }`}
  >
    {icon}
    {children}
  </button>
);

const MoreMenu = ({
  isAdmin,
  rotating,
  onDetails,
  onInvite,
  onRotateCookies,
  onDissolve,
}: {
  isAdmin: boolean;
  rotating: boolean;
  onDetails: () => void;
  onInvite: () => void;
  onRotateCookies: () => void;
  onDissolve: () => void;
}) => {
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return undefined;
    const onDown = (e: PointerEvent) => {
      if (wrap.current && !wrap.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('pointerdown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('pointerdown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const pick = (fn: () => void) => () => {
    setOpen(false);
    fn();
  };

  return (
    <div ref={wrap} className="relative">
      <button
        type="button"
        aria-label="More options"
        aria-expanded={open}
        title="More options"
        onClick={() => setOpen((o) => !o)}
        className={`${round} ${open ? 'bg-muted/70 text-foreground' : neutral}`}
      >
        <MoreHorizontal className="h-5 w-5" />
      </button>
      {open && (
        <div className="absolute bottom-full right-0 z-10 mb-2 w-60 rounded-xl border border-border/50 bg-card p-1 shadow-xl">
          <MenuItem icon={<Info className="h-4 w-4" />} onClick={pick(onDetails)}>
            Call details
          </MenuItem>
          {isAdmin && (
            <>
              <MenuItem icon={<UserPlus className="h-4 w-4" />} onClick={pick(onInvite)}>
                Invite
              </MenuItem>
              <MenuItem
                icon={rotating ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
                onClick={pick(onRotateCookies)}
                disabled={rotating}
                title="Invalidate appointment cookies; kicked peers cannot rejoin with old cookies"
              >
                Rotate cookies
              </MenuItem>
              <MenuItem
                icon={<Trash2 className="h-4 w-4" />}
                onClick={pick(onDissolve)}
                title="Owner-only; dissolves the session for everyone"
                danger
              >
                Dissolve
              </MenuItem>
            </>
          )}
        </div>
      )}
    </div>
  );
};

// CallControlBar holds the in-call controls: pinned to the bottom of the screen
// on phones, under the stage on wider screens.
export const CallControlBar = ({
  muted,
  micReady,
  onToggleMute,
  video,
  panel,
  onTogglePanel,
  participantCount,
  unreadChat,
  isAdmin,
  busyAdmin,
  onInvite,
  onRotateCookies,
  onDissolve,
  onLeave,
  concealed,
}: {
  muted: boolean;
  micReady: boolean;
  onToggleMute: () => void;
  video: VideoCall | null;
  panel: CallPanelView | null;
  onTogglePanel: (view: CallPanelView) => void;
  participantCount: number;
  unreadChat: number;
  isAdmin: boolean;
  busyAdmin: string | null;
  onInvite: () => void;
  onRotateCookies: () => void;
  onDissolve: () => void;
  onLeave: () => void;
  // concealed hides the bar on phones while a dialog is open, so it covers nothing.
  concealed?: boolean;
}) => {
  const state = useVideoCall(video);
  const note = cameraNote(state);
  return (
    <div
      className={`fixed inset-x-0 bottom-0 z-50 border-t border-border/50 bg-card/95 px-3 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] backdrop-blur md:sticky md:bottom-3 md:z-20 md:rounded-2xl md:border md:pb-3 md:shadow-lg ${
        concealed ? 'max-md:hidden' : ''
      }`}
    >
      {note && (
        <p role="status" className="mx-auto mb-2 max-w-md text-center text-[11px] text-destructive">
          {note}
        </p>
      )}
      <div className="mx-auto flex max-w-md items-center justify-center gap-1.5 sm:gap-3">
        <button
          type="button"
          aria-label={muted ? 'Muted' : 'Mic on'}
          aria-pressed={muted}
          title={muted ? 'Unmute the microphone' : 'Mute the microphone'}
          onClick={onToggleMute}
          disabled={!micReady}
          className={`${round} ${muted ? 'bg-warning/20 text-warning hover:bg-warning/30' : neutral}`}
        >
          {muted ? <MicOff className="h-5 w-5" /> : <Mic className="h-5 w-5" />}
        </button>
        <CameraButton video={video} state={state} />
        <button
          type="button"
          aria-label="Participants"
          aria-pressed={panel === 'people'}
          title="Participants"
          onClick={() => onTogglePanel('people')}
          className={`${round} ${panel === 'people' ? 'bg-primary/20 text-primary' : neutral}`}
        >
          <Users className="h-5 w-5" />
          {participantCount > 1 && <Badge>{participantCount}</Badge>}
        </button>
        <button
          type="button"
          aria-label="Chat"
          aria-pressed={panel === 'chat'}
          title="Call chat"
          onClick={() => onTogglePanel('chat')}
          className={`${round} ${panel === 'chat' ? 'bg-primary/20 text-primary' : neutral}`}
        >
          <MessageSquare className="h-5 w-5" />
          {unreadChat > 0 && <Badge>{unreadChat > 9 ? '9+' : unreadChat}</Badge>}
        </button>
        <MoreMenu
          isAdmin={isAdmin}
          rotating={busyAdmin === 'rotate'}
          onDetails={() => onTogglePanel('details')}
          onInvite={onInvite}
          onRotateCookies={onRotateCookies}
          onDissolve={onDissolve}
        />
        <button
          type="button"
          aria-label="Leave"
          title="Leave the call"
          onClick={onLeave}
          className="inline-flex h-11 min-w-[44px] shrink-0 items-center justify-center gap-2 rounded-full bg-destructive px-3.5 text-sm font-semibold text-destructive-foreground transition-colors hover:bg-destructive/90 sm:h-12 sm:px-5"
        >
          <PhoneOff className="h-5 w-5" />
          <span className="hidden sm:inline">Leave</span>
        </button>
      </div>
    </div>
  );
};
