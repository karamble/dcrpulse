// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Radio } from 'lucide-react';
import {
  RTDTSession,
  dissolveRTDTSession,
  joinRTDTSession,
  kickRTDTPeer,
  leaveRTDTSession,
  listRTDTSessions,
  rotateRTDTCookies,
} from '../../services/bisonrelayApi';
import { useBisonrelayLive } from './BisonrelayLiveProvider';
import {
  inSecureContext,
  RealtimeAudioPipeline,
  supportsWebCodecsAudio,
} from './realtime/AudioPipeline';
import { IncomingInviteBanner } from './realtime/IncomingInviteBanner';
import { InviteToRoomModal } from './realtime/InviteToRoomModal';
import { RoomList } from './realtime/RoomList';
import { callPhase, hasOwnerKey, isOwner } from './realtime/callPhase';
import { OUTGOING_RINGBACK, startRinger } from './realtime/ringer';
import { useCallVideo } from './realtime/useCallVideo';
import { IconCircle } from './realtime/ui';
import { CallEndedScreen } from './realtime/call/CallEndedScreen';
import { CallWaitingScreen } from './realtime/call/CallWaitingScreen';
import { InCallView } from './realtime/call/InCallView';
import { otherParty } from './realtime/call/participants';
import { useCallDirectory } from './realtime/call/useCallDirectory';
import { MISSED_AFTER_MS } from '../../hooks/useIncomingCalls';
import { shallowEqual } from '../../utils/shallowEqual';
import { apiError } from '../../utils/apiError';

const readHashRoom = (): string | null => {
  const h = window.location.hash.replace(/^#/, '');
  if (!h.startsWith('realtime')) return null;
  const rest = h.slice('realtime'.length);
  const m = rest.match(/^\/room\/([0-9a-fA-F]{64})$/);
  return m ? m[1] : null;
};

const navigateTo = (hash: string): void => {
  window.location.hash = hash;
};

export const BisonrelayRealtime = () => {
  const [activeRV, setActiveRV] = useState<string | null>(readHashRoom);

  useEffect(() => {
    const onHashChange = () => setActiveRV(readHashRoom());
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  // Order matters: an insecure context hides WebCodecs, so asking "is it
  // missing?" first would blame the browser for the page's own URL.
  if (!inSecureContext()) {
    return <InsecureContext />;
  }
  if (!supportsWebCodecsAudio()) {
    return <ChromeRequired />;
  }

  const goToRoom = (rv: string) => navigateTo(`realtime/room/${rv}`);

  return (
    <div className="space-y-4">
      <IncomingInviteBanner activeRV={activeRV} onAccepted={goToRoom} />
      {activeRV ? (
        <ActiveCallView key={activeRV} rv={activeRV} onLeave={() => navigateTo('realtime')} />
      ) : (
        <RoomList onOpen={goToRoom} />
      )}
    </div>
  );
};

// GateCard explains why calls cannot run in this browser or on this address.
const GateCard = ({ title, children }: { title: string; children: ReactNode }) => (
  <div className="rounded-2xl bg-gradient-card border border-border/50 px-5 py-8 sm:py-10 flex flex-col items-center text-center gap-4">
    <IconCircle tone="warning" size="lg">
      <Radio className="h-7 w-7" />
    </IconCircle>
    <div className="space-y-2 max-w-lg">
      <h3 className="text-base font-semibold">{title}</h3>
      {children}
    </div>
  </div>
);

// Nothing here offers a copy button: the clipboard needs a secure page too.
const Code = ({ children }: { children: ReactNode }) => (
  <p className="rounded-xl bg-background/60 border border-border/50 px-3 py-2 font-mono text-xs break-all text-foreground select-all">
    {children}
  </p>
);

const AccessWay = ({ title, children }: { title: string; children: ReactNode }) => (
  <li className="rounded-xl border border-border/50 p-4 space-y-2">
    <h4 className="text-sm font-semibold text-foreground">{title}</h4>
    {children}
  </li>
);

const HTTPS_GUIDE = 'https://github.com/karamble/dcrpulse/blob/master/docs/deployment/https-access.md';

// Served over plain HTTP on something other than localhost. Nothing about the
// browser is wrong, so say what is.
const InsecureContext = () => {
  const { host, hostname, port, pathname, hash } = window.location;
  const httpPort = port || '80';
  return (
    <GateCard title="Calls need a secure connection">
      <p className="text-sm text-muted-foreground">
        Browsers only allow the microphone and the camera on an HTTPS page. This
        one is open over plain HTTP from{' '}
        <span className="font-mono break-all">{host}</span>, and a VPN does not
        change that. Pick the way that fits your server:
      </p>
      <ul className="space-y-3 pt-2 text-left text-sm text-muted-foreground">
        <AccessWay title="Umbrel 2.0 or later">
          <p>
            Umbrel serves the same address over HTTPS, on your network and over a
            VPN. The browser may warn you the first time.
          </p>
          <a
            href={`https://${host}${pathname}${hash}`}
            className="inline-block font-medium text-primary hover:underline break-all"
          >
            Open https://{host}
          </a>
        </AccessWay>
        <AccessWay title="Tailscale on TrueNAS, ZimaOS or Docker">
          <p>Turn on HTTPS certificates in Tailscale, then run this on the server:</p>
          <Code>tailscale serve --bg --https=8443 http://127.0.0.1:{httpPort}</Code>
          <p>
            Add the <span className="font-mono">ts.net</span> name it prints to
            Allowed Hosts in the TrueNAS app, or to{' '}
            <span className="font-mono break-all">DASHBOARD_ALLOWED_HOSTS</span> on
            ZimaOS and Docker. Then open that address.
          </p>
        </AccessWay>
        <AccessWay title="NetBird or your own domain">
          <p>
            Put a reverse proxy with an HTTPS certificate in front of the
            dashboard and allow its name the same way.
          </p>
        </AccessWay>
        <AccessWay title="From a computer with SSH access">
          <Code>ssh -L 8135:127.0.0.1:{httpPort} user@{hostname}</Code>
          <p>
            Then open <span className="font-mono">http://localhost:8135</span>.
          </p>
        </AccessWay>
      </ul>
      <p className="text-sm">
        <a
          href={HTTPS_GUIDE}
          target="_blank"
          rel="noopener noreferrer"
          className="text-primary hover:underline"
        >
          Step-by-step guide
        </a>
      </p>
    </GateCard>
  );
};

const ChromeRequired = () => (
  <GateCard title="Calls require Chrome 130+ or Firefox 130+">
    <p className="text-sm text-muted-foreground">
      Calls use the browser's WebCodecs encoders and decoders for Opus audio
      frames. Safari support is not yet available.
    </p>
  </GateCard>
);

// ownsInstantCall: an instant call we started ends for both sides only when we
// dissolve it. A plain leave tells nobody, and the other side keeps a dead call.
const ownsInstantCall = (s: RTDTSession | null): boolean => !!s && s.is_instant && isOwner(s);

// isOneToOne: an instant call between exactly two people. Only such a call is
// over when the other side leaves; a group call goes on for those still in it.
const isOneToOne = (s: RTDTSession | null): boolean => !!s && s.is_instant && s.size === 2;

const ActiveCallView = ({ rv, onLeave }: { rv: string; onLeave: () => void }) => {
  const [pipeline, setPipeline] = useState<RealtimeAudioPipeline | null>(null);
  const [connected, setConnected] = useState(false);
  const [muted, setMuted] = useState(false);
  const mutedRef = useRef(false);
  const [err, setErr] = useState<string | null>(null);
  const [sendErr, setSendErr] = useState<string | null>(null);
  const [packetsSent, setPacketsSent] = useState(0);
  const [packetsInbound, setPacketsInbound] = useState(0);
  const [session, setSession] = useState<RTDTSession | null>(null);
  // Per-peer ticker state: regenerated every 250ms so the speaking
  // indicator + buffer-depth UI stay live without a heavier polling loop.
  const [livePeerIDs, setLivePeerIDs] = useState<number[]>([]);
  const [speakingMap, setSpeakingMap] = useState<Record<number, boolean>>({});
  const [bufferDepthMap, setBufferDepthMap] = useState<Record<number, number>>({});
  const [peerGains, setPeerGains] = useState<Record<number, number>>({});
  // Allowance ledger: count refresh events + cumulative matoms added.
  // BR doesn't expose the current remaining balance through the public
  // API, so a true progress bar is not possible from v1. We surface the
  // last refresh delta + time-since instead.
  const [allowanceRefreshes, setAllowanceRefreshes] = useState(0);
  const [allowanceAddedBytes, setAllowanceAddedBytes] = useState(0);
  const [lastRefreshAt, setLastRefreshAt] = useState<number | null>(null);
  const [showInvite, setShowInvite] = useState(false);
  const [busyAdmin, setBusyAdmin] = useState<string | null>(null);
  const [reconnecting, setReconnecting] = useState<{ attempt: number; nextMs: number } | null>(null);
  const [waitedTooLong, setWaitedTooLong] = useState(false);
  const [rttMs, setRttMs] = useState<number | null>(null);
  const [joinFailed, setJoinFailed] = useState(false);
  const joinTried = useRef<string | null>(null);
  const [answeredBy, setAnsweredBy] = useState<string | null>(null);
  // Peers that have just left: shown briefly with a badge, then removed. `gone`
  // is what keeps them out of the list afterwards, since Bison Relay still
  // counts them among the session's publishers.
  const [departed, setDeparted] = useState<Record<number, string>>({});
  const [gone, setGone] = useState<number[]>([]);
  // ended replaces the call view once an outgoing call is declined or nobody
  // answered, so the user sees why it stopped.
  const [ended, setEnded] = useState<{ title: string; detail: string } | null>(null);
  // The event listener and the tab-close handler outlive renders; they read
  // the session from here to know whether we own the call.
  const sessionRef = useRef<RTDTSession | null>(null);
  const { addListener } = useBisonrelayLive();
  const directory = useCallDirectory();

  const phase = callPhase(session, joinFailed);
  const callIsLive = phase === 'live';
  const ringingOut = phase === 'ringing' && !ended;
  const video = useCallVideo(pipeline, rv);

  useEffect(() => {
    sessionRef.current = session;
  }, [session]);

  // The caller hears a ringback while the other side has not answered.
  useEffect(() => {
    if (!ringingOut) return undefined;
    return startRinger(OUTGOING_RINGBACK, 3000);
  }, [ringingOut]);

  // Nobody answering within a minute ends the call on both sides; the other
  // side's card turns into a missed call at the same time.
  useEffect(() => {
    if (!ringingOut) return undefined;
    const id = setTimeout(() => {
      void dissolveRTDTSession(rv).catch(() => undefined);
      setEnded({ title: 'No answer', detail: 'Nobody answered within a minute, so the call was ended.' });
    }, MISSED_AFTER_MS);
    return () => clearTimeout(id);
  }, [ringingOut, rv]);

  // The pipeline waits until Bison Relay has actually joined us. Starting it
  // sooner only spends the reconnect ladder on 409s, and the audio socket has
  // nothing to attach to until the live session exists. The ladder stays for
  // real transients once we are live.
  useEffect(() => {
    if (!callIsLive) return undefined;
    let active = true;
    const p = new RealtimeAudioPipeline({
      rv,
      initialMuted: mutedRef.current,
      callbacks: {
        onConnected: () => {
          if (!active) return;
          setConnected(true);
          setReconnecting(null);
        },
        onDisconnected: () => { if (active) setConnected(false); },
        onReconnecting: (attempt, nextMs) => {
          if (active) setReconnecting({ attempt, nextMs });
        },
        onError: (msg) => { if (active) setErr(msg); },
        onInboundFrame: () => { if (active) setPacketsInbound((n) => n + 1); },
      },
    });
    p.start().catch((e) => { if (active) setErr(e?.message ?? String(e)); });
    setPipeline(p);
    return () => {
      active = false;
      p.stop();
      setConnected(false);
      setPipeline((current) => current === p ? null : current);
    };
  }, [rv, callIsLive]);

  // Tick outbound packet counter + per-peer activity / buffer state. Each
  // setter keeps the previous value when nothing changed, so a quiet call
  // ticks without re-rendering the peer grid.
  useEffect(() => {
    if (!pipeline) return;
    const id = setInterval(() => {
      const c = pipeline.outboundCounters();
      setPacketsSent(c.sent);
      const ids = pipeline.livePeerIDs();
      setLivePeerIDs((prev) =>
        prev.length === ids.length && prev.every((v, i) => v === ids[i]) ? prev : ids,
      );
      const speaking: Record<number, boolean> = {};
      const depth: Record<number, number> = {};
      for (const id of ids) {
        speaking[id] = pipeline.hasRecentSpeech(id, 250);
        const s = pipeline.peerStats(id);
        if (s) depth[id] = s.bufferDepthMs;
      }
      setSpeakingMap((prev) => (shallowEqual(prev, speaking) ? prev : speaking));
      setBufferDepthMap((prev) => (shallowEqual(prev, depth) ? prev : depth));
    }, 500);
    return () => clearInterval(id);
  }, [pipeline]);

  // Pull session metadata so we can map peerID -> nick/alias. Refresh on
  // every rtdt-* event for our session.
  const reloadSession = useCallback(async () => {
    try {
      const all = await listRTDTSessions();
      const ours = all.find((s) => s.rv === rv) ?? null;
      setSession(ours);
    } catch {
      /* leave previous */
    }
  }, [rv]);

  // While waiting to be joined, refetch on a timer as well as on events: the
  // join can land before this view mounts (answering from the pill navigates
  // afterwards), and a reload produces no event at all.
  useEffect(() => {
    if (callIsLive || ended) return undefined;
    const id = setInterval(() => void reloadSession(), 2000);
    return () => clearInterval(id);
  }, [callIsLive, ended, reloadSession]);

  // Bison Relay joins both ends of an instant call by itself, but it joins
  // nobody into a room, so accepting a room invitation would otherwise leave
  // the user sitting outside it. Join once the owner's publisher entry is here:
  // that is the same condition the room list gates its Join button on, and it
  // means brclientd will not refuse us for having no keys yet.
  useEffect(() => {
    if (!session || session.live || session.is_instant) return;
    if (!hasOwnerKey(session)) return;
    if (joinTried.current === rv) return;
    joinTried.current = rv;
    joinRTDTSession(rv)
      .then(() => reloadSession())
      .catch((e: any) => {
        // The owner's own join from the create dialog may still be in flight,
        // and Bison Relay reports a second one as already pending. That is the
        // join we wanted, so wait for it rather than calling this a failure.
        const msg = apiError(e, '');
        if (/already|pending|maintained/i.test(msg)) {
          void reloadSession();
          return;
        }
        setJoinFailed(true);
        setErr(apiError(e, 'Could not join this room'));
      });
  }, [session, rv, reloadSession]);

  // A different room starts its own attempt.
  useEffect(() => {
    joinTried.current = null;
    setJoinFailed(false);
  }, [rv]);

  // Bison Relay delivers invitations store-and-forward, so a slow answer is
  // normal once a call was answered or a room is being joined. Say so after a
  // minute rather than tearing it down; an unanswered outgoing call ends above.
  useEffect(() => {
    if (callIsLive) {
      setWaitedTooLong(false);
      return undefined;
    }
    const id = setTimeout(() => setWaitedTooLong(true), 60000);
    return () => clearTimeout(id);
  }, [callIsLive, rv]);

  // markDeparted shows a peer as gone for a moment, then removes them and
  // releases their decoder. Without the release they would stay in the
  // pipeline's peer set and go on being listed as live for the whole call.
  const markDeparted = useCallback(
    (peerID: number, label: string) => {
      if (!peerID) return;
      setDeparted((prev) => ({ ...prev, [peerID]: label }));
      setTimeout(() => {
        setDeparted((prev) => {
          const next = { ...prev };
          delete next[peerID];
          return next;
        });
        setGone((prev) => (prev.includes(peerID) ? prev : [...prev, peerID]));
        pipeline?.dropPeer(peerID);
        video?.dropPeer(peerID);
      }, 3000);
    },
    [pipeline, video],
  );

  useEffect(() => {
    reloadSession();
    return addListener((evt) => {
      if (!evt.type.startsWith('rtdt-')) return;
      const payload = (evt.payload ?? {}) as Record<string, unknown>;

      // Round-trip time is per-connection and carries no sessRV, so it has to
      // be read before the session filter. It also arrives on every ping, which
      // is why it must never fall through to a session refetch.
      if (evt.type === 'rtdt-rtt') {
        setRttMs(Number(payload.rttNs ?? 0) / 1e6);
        return;
      }

      // Every remaining event carries a sessRV; one that does not is not ours
      // to act on.
      if (String(payload.sessRV ?? '') !== rv) return;

      switch (evt.type) {
        case 'rtdt-allowance-refreshed': {
          const added = Number(payload.addAllowance ?? 0);
          setAllowanceRefreshes((n) => n + 1);
          setAllowanceAddedBytes((b) => b + added);
          setLastRefreshAt(Date.now());
          break;
        }
        case 'rtdt-send-error':
          setSendErr(String(payload.error ?? 'send error'));
          break;
        case 'rtdt-invite-accepted':
          setAnsweredBy(String(payload.acceptorNick || payload.acceptor || '') || 'They');
          break;
        case 'rtdt-invite-canceled':
          // The other side declined; Bison Relay has already ended the call here.
          setEnded({
            title: 'Call declined',
            detail: `${String(payload.byNick || payload.by || '') || 'They'} declined the call.`,
          });
          break;
        case 'rtdt-peer-joined': {
          // A peer coming back clears any departure we were showing for them.
          const pid = Number(payload.peerID ?? 0);
          setGone((prev) => prev.filter((x) => x !== pid));
          setDeparted((prev) => {
            if (!(pid in prev)) return prev;
            const next = { ...prev };
            delete next[pid];
            return next;
          });
          break;
        }
        case 'rtdt-peer-exited':
          markDeparted(Number(payload.peerID ?? 0), 'Left');
          // A 1:1 call we own is over once the other side hangs up, as in bruig.
          if (ownsInstantCall(sessionRef.current) && isOneToOne(sessionRef.current)) {
            void dissolveRTDTSession(rv).catch(() => undefined);
            onLeave();
            return;
          }
          break;
        case 'rtdt-peer-stalled':
          // Removed from the server's member list rather than gone quiet.
          markDeparted(Number(payload.peerID ?? 0), 'Dropped');
          break;
        case 'rtdt-chat':
          // RTDTChatPanel owns this; refetching the session per message is
          // pure waste on a busy call.
          return;
        case 'rtdt-peer-sound-changed':
        case 'rtdt-hot-audio':
          // Dead for us by design: both are raised from Bison Relay's own audio
          // path, which never sees our frames because call audio rides the
          // Random stream. The speaking indicator comes from received frames.
          return;
        case 'rtdt-call-cost':
          // The new total rides on the session; the refetch below picks it up.
          break;
        case 'rtdt-session-updated':
        case 'rtdt-live-joined':
        case 'rtdt-joined-instant-call':
          // Handled by the refetch below rather than here: the publishers list
          // and the live flag are what carry callPhase from ringing to live.
          break;
        case 'rtdt-kicked':
        case 'rtdt-removed':
        case 'rtdt-dissolved':
          // RealtimeToast says who did it and why; this only has to leave.
          onLeave();
          return;
      }
      reloadSession();
    });
  }, [addListener, markDeparted, onLeave, reloadSession, rv]);

  // Best-effort leave on tab close so other peers see us drop; a 1:1 call we
  // own is dissolved so the other side's call ends too.
  useEffect(() => {
    const onBeforeUnload = () => {
      try {
        const action = ownsInstantCall(sessionRef.current) ? 'dissolve' : 'leave';
        navigator.sendBeacon(`/api/br/rtdt/sessions/${rv}/${action}`);
      } catch {
        /* ignore */
      }
    };
    window.addEventListener('beforeunload', onBeforeUnload);
    return () => window.removeEventListener('beforeunload', onBeforeUnload);
  }, [rv]);

  const handleHangup = async () => {
    if (pipeline) pipeline.stop();
    try {
      if (ownsInstantCall(sessionRef.current)) await dissolveRTDTSession(rv);
      else await leaveRTDTSession(rv);
    } catch {
      /* ignore */
    }
    onLeave();
  };

  const handleDissolve = async () => {
    if (pipeline) pipeline.stop();
    try {
      await dissolveRTDTSession(rv);
    } catch {
      /* ignore */
    }
    onLeave();
  };

  const handleMuteToggle = () => {
    if (!pipeline) return;
    const next = !mutedRef.current;
    mutedRef.current = next;
    pipeline.setMuted(next);
    setMuted(next);
  };

  const handlePeerGainChange = (peerID: number, gain: number) => {
    if (!pipeline) return;
    pipeline.setPeerGain(peerID, gain);
    setPeerGains((prev) => ({ ...prev, [peerID]: gain }));
  };

  const handleKickPeer = async (peerID: number) => {
    if (busyAdmin) return;
    setBusyAdmin(`kick-${peerID}`);
    try {
      // 2-hour default ban; bruig uses the same default.
      await kickRTDTPeer(rv, peerID, 7200);
    } catch (e: any) {
      setErr(apiError(e, 'Kick failed'));
    } finally {
      setBusyAdmin(null);
    }
  };

  const handleRotateCookies = async () => {
    if (busyAdmin) return;
    setBusyAdmin('rotate');
    try {
      await rotateRTDTCookies(rv);
    } catch (e: any) {
      setErr(apiError(e, 'Rotate failed'));
    } finally {
      setBusyAdmin(null);
    }
  };

  // Build a peerID -> display label map from session metadata. Falls back to
  // the contact's nick, then to the raw peer id (joined peer not yet in the
  // publisher list, or unknown user).
  const peerLabel = useCallback(
    (peerID: number): string => {
      if (!session) return `peer ${peerID}`;
      const pub = session.publishers.find((p) => p.peer_id === peerID);
      if (pub && pub.alias) return pub.alias;
      const uid = pub?.uid || session.members.find((m) => m.peer_id === peerID)?.uid;
      return (uid && directory.lookup(uid)?.nick) || `peer ${peerID}`;
    },
    [session, directory],
  );

  const handleRetryJoin = () => {
    setErr(null);
    setJoinFailed(false);
    joinTried.current = null;
    void reloadSession();
  };

  const peer = otherParty(session, directory, answeredBy);

  if (ended) {
    return <CallEndedScreen title={ended.title} detail={ended.detail} peer={peer} onClose={onLeave} />;
  }

  // Until Bison Relay has joined us there is no audio to show and nothing to
  // attach a socket to, so the call renders as what it actually is: a wait.
  if (!callIsLive) {
    return (
      <CallWaitingScreen
        phase={phase}
        answeredBy={answeredBy}
        waitedTooLong={waitedTooLong}
        err={err}
        rv={rv}
        peer={peer}
        roomName={session?.description}
        onJoin={handleRetryJoin}
        onAction={phase === 'not-joined' ? onLeave : handleHangup}
      />
    );
  }

  return (
    <>
      <InCallView
        rv={rv}
        session={session}
        connected={connected}
        reconnecting={reconnecting}
        err={err}
        sendErr={sendErr}
        onDismissSendErr={() => setSendErr(null)}
        muted={muted}
        onToggleMute={handleMuteToggle}
        video={video}
        livePeerIDs={livePeerIDs}
        speakingMap={speakingMap}
        bufferDepthMap={bufferDepthMap}
        peerGains={peerGains}
        departed={departed}
        gone={gone}
        directory={directory}
        peerLabel={peerLabel}
        onPeerGainChange={handlePeerGainChange}
        onKickPeer={handleKickPeer}
        busyAdmin={busyAdmin}
        onInvite={() => setShowInvite(true)}
        onRotateCookies={handleRotateCookies}
        onDissolve={handleDissolve}
        onLeave={handleHangup}
        stats={{
          packetsSent,
          packetsInbound,
          livePeers: livePeerIDs.length,
          allowanceRefreshes,
          allowanceAddedBytes,
          lastRefreshAt,
          rttMs,
          paidMatoms: session?.paid_matoms ?? 0,
        }}
        dialogOpen={showInvite}
      />
      {showInvite && session && (
        <InviteToRoomModal
          session={session}
          onClose={() => setShowInvite(false)}
          onInvited={() => setShowInvite(false)}
        />
      )}
    </>
  );
};
