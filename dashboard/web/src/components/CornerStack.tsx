// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useWalletReady } from '../hooks/useWalletReady';
import { AlertsPill } from './alerts/AlertsPill';
import { IncomingCallPill } from './bisonrelay/realtime/IncomingCallPill';
import { RealtimeToast } from './bisonrelay/realtime/RealtimeToast';
import { SharedWalletPill } from './wallet/shared/SharedWalletPill';

// CornerStack holds everything that floats bottom-right, so whichever of them
// show never overlap: the alerts pill at the foot, a ringing call right above
// it, then shared-wallet requests, then call notices. The empty stack lets
// clicks through; each card takes its own.
export const CornerStack = () => {
  // A watch-only wallet has no shared wallets, so nothing polls for them.
  const { loading, isWatchOnly } = useWalletReady();
  return (
    <div className="fixed bottom-4 inset-x-3 z-40 flex flex-col-reverse items-end gap-3 pointer-events-none sm:inset-x-auto sm:right-4">
      <AlertsPill />
      <IncomingCallPill />
      {!loading && !isWatchOnly && <SharedWalletPill />}
      <RealtimeToast />
    </div>
  );
};
