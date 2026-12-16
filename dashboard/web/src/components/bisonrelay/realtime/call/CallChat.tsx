// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState } from 'react';
import { Send } from 'lucide-react';
import {
  BisonrelayLiveEvent,
  getBisonrelayRTDTMessages,
  sendBisonrelayRTDTChat,
} from '../../../../services/bisonrelayApi';
import { apiError } from '../../../../utils/apiError';
import { useBisonrelayLive } from '../../BisonrelayLiveProvider';

// RTDTChatPanel is the in-call text chat: history from the daemon's
// session-lifetime buffer, live append via the rtdt-chat event, plus a send
// box. Own messages are appended optimistically since the library does not
// loop them back. It stays mounted while hidden so nothing is missed;
// onIncoming reports each message from someone else.
export const RTDTChatPanel = ({
  rv,
  peerLabel,
  active = true,
  onIncoming,
}: {
  rv: string;
  peerLabel: (peerID: number) => string;
  active?: boolean;
  onIncoming?: () => void;
}) => {
  const [msgs, setMsgs] = useState<{ label: string; message: string; ts: number }[]>([]);
  const [draft, setDraft] = useState('');
  const [sending, setSending] = useState(false);
  const [chatErr, setChatErr] = useState<string | null>(null);
  const { addListener } = useBisonrelayLive();
  const endRef = useRef<HTMLDivElement | null>(null);
  const peerLabelRef = useRef(peerLabel);
  peerLabelRef.current = peerLabel;
  const onIncomingRef = useRef(onIncoming);
  onIncomingRef.current = onIncoming;

  useEffect(() => {
    getBisonrelayRTDTMessages(rv)
      .then((list) =>
        setMsgs(
          list.map((m) => ({
            label: peerLabelRef.current(m.peer_id),
            message: m.message,
            ts: m.timestamp,
          })),
        ),
      )
      .catch(() => {
        /* older daemon without the endpoint; panel starts empty */
      });
  }, [rv]);

  useEffect(() => {
    return addListener((evt: BisonrelayLiveEvent) => {
      if (evt.type !== 'rtdt-chat') return;
      const p = (evt.payload ?? {}) as Record<string, unknown>;
      if (p.sessRV !== rv) return;
      setMsgs((prev) => [
        ...prev,
        {
          label: peerLabelRef.current(Number(p.peerID ?? 0)),
          message: String(p.message ?? ''),
          ts: Number(p.ts ?? 0),
        },
      ]);
      onIncomingRef.current?.();
    });
  }, [addListener, rv]);

  useEffect(() => {
    if (active) endRef.current?.scrollIntoView({ block: 'nearest' });
  }, [msgs, active]);

  const send = async (e: React.FormEvent) => {
    e.preventDefault();
    const text = draft.trim();
    if (!text || sending) return;
    setSending(true);
    setChatErr(null);
    try {
      await sendBisonrelayRTDTChat(rv, text);
      setMsgs((prev) => [
        ...prev,
        { label: 'you', message: text, ts: Math.floor(Date.now() / 1000) },
      ]);
      setDraft('');
    } catch (err: any) {
      setChatErr(apiError(err, 'Send failed'));
    } finally {
      setSending(false);
    }
  };

  return (
    <div className="flex flex-col gap-2 p-3">
      <div className="max-h-[45vh] min-h-[8rem] overflow-y-auto space-y-1.5 lg:max-h-[50vh]">
        {msgs.length === 0 ? (
          <p className="text-xs text-muted-foreground italic">No messages yet.</p>
        ) : (
          msgs.map((m, i) => (
            <div key={i} className="text-sm break-words">
              <span className="font-medium text-foreground/90">{m.label}</span>
              <span className="text-muted-foreground"> {m.message}</span>
            </div>
          ))
        )}
        <div ref={endRef} />
      </div>
      {chatErr && <p className="text-xs text-destructive break-words">{chatErr}</p>}
      <form onSubmit={send} className="flex items-center gap-2">
        <input
          type="text"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="Message the call…"
          disabled={sending}
          className="min-h-[44px] flex-1 min-w-0 px-3 rounded-lg bg-background border border-border text-foreground text-sm focus:outline-none focus:border-primary disabled:opacity-50"
        />
        <button
          type="submit"
          disabled={!draft.trim() || sending}
          className="inline-flex h-11 w-11 items-center justify-center rounded-lg bg-primary/20 text-primary hover:bg-primary/30 transition-colors disabled:opacity-50"
          aria-label="Send"
        >
          <Send className="h-4 w-4" />
        </button>
      </form>
    </div>
  );
};
