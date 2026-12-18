// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Loader2 } from 'lucide-react';
import { PassphraseModal } from '../PassphraseModal';
import { acceptMsigInvite, declineMsigInvite } from '../../../services/msigApi';
import { apiError } from '../../../utils/apiError';
import { Alert } from '../../common/Alert';

// InviteActions answers one shared wallet invitation. Accepting creates the
// wallet's dedicated account, so it asks for the passphrase; declining never does.
export const InviteActions = ({
  tempId,
  manual,
  onChanged,
}: {
  tempId: string;
  // manual invitations land on the Coordination card, where the acceptance waits.
  manual: boolean;
  onChanged: () => void;
}) => {
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false);
  const [askPass, setAskPass] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const decline = async (reason?: string) => {
    if (busy) return;
    setBusy(true);
    setErr(null);
    try {
      await declineMsigInvite(tempId, reason);
      onChanged();
    } catch (e: any) {
      setErr(apiError(e, 'Could not answer the invitation'));
    } finally {
      setBusy(false);
    }
  };

  // The one place a decline is asked for, so a confirmation step hooks in here.
  const requestDecline = () => decline();

  const accept = async (passphrase: string) => {
    setErr(null);
    try {
      await acceptMsigInvite(tempId, passphrase);
      setAskPass(false);
      onChanged();
      if (manual) navigate(`/wallet/shared/${encodeURIComponent(tempId)}#coordination`);
    } catch (e: any) {
      setErr(apiError(e, 'Could not accept the invitation'));
      throw e;
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2 flex-wrap">
        <button
          type="button"
          onClick={requestDecline}
          disabled={busy}
          className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm disabled:opacity-50"
        >
          Decline
        </button>
        <button
          type="button"
          onClick={() => setAskPass(true)}
          disabled={busy}
          className="px-3 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 inline-flex items-center gap-2"
        >
          {busy && <Loader2 className="h-4 w-4 animate-spin" />}
          Accept
        </button>
      </div>
      {err && (
        <Alert tone="error" size="sm">
          {err}
        </Alert>
      )}
      <PassphraseModal
        isOpen={askPass}
        title="Join the shared wallet"
        description="Your wallet passphrase creates this wallet's dedicated account. Only the account's extended public key is shared with cosigners."
        submitLabel="Accept invitation"
        busyLabel="Joining..."
        onSubmit={accept}
        onClose={() => setAskPass(false)}
      />
    </div>
  );
};
