// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { PhoneOff } from 'lucide-react';
import { btn } from '../ui';
import { CallFace } from './CallWaitingScreen';
import type { CallPeer } from './participants';

// CallEndedScreen replaces an outgoing call that was declined or went
// unanswered, so the user sees why it stopped.
export const CallEndedScreen = ({
  title,
  detail,
  peer,
  onClose,
}: {
  title: string;
  detail: string;
  peer: CallPeer | null;
  onClose: () => void;
}) => (
  <div className="rounded-2xl bg-gradient-card border border-border/50 px-5 py-8 sm:py-12 flex flex-col items-center text-center gap-5">
    <CallFace peer={peer} icon={<PhoneOff className="h-7 w-7" />} />
    <div className="space-y-1.5 max-w-sm">
      <h3 className="text-base font-semibold flex items-center justify-center gap-2">
        <PhoneOff className="h-4 w-4 text-muted-foreground" /> {title}
      </h3>
      <p className="text-xs text-muted-foreground">{detail}</p>
    </div>
    <button type="button" onClick={onClose} className={btn.secondary}>
      Close
    </button>
  </div>
);
