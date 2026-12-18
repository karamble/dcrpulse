// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { PassphraseModal } from '../PassphraseModal';
import { acceptMsigInvite, declineMsigInvite } from '../../../services/msigApi';
import { apiError } from '../../../utils/apiError';
import { Alert } from '../../common/Alert';
import { DeclineModal } from './DeclineModal';
import { passphraseRejected } from './passphraseRejected';

// InviteActions answers one shared wallet invitation. Accepting creates the
// wallet's dedicated account, so it asks for the passphrase; declining never does.
export const InviteActions = ({
  tempId,
  label,
  inviter,
  manual,
  onChanged,
}: {
  tempId: string;
  label: string;
  // inviter is who sent the invitation; a decline and its reason go to them.
  inviter: string;
  // manual invitations land on the Coordination card, where the acceptance waits.
  manual: boolean;
  onChanged: () => void;
}) => {
  const navigate = useNavigate();
  const [askPass, setAskPass] = useState(false);
  const [askDecline, setAskDecline] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const decline = async (reason: string) => {
    await declineMsigInvite(tempId, reason || undefined);
    onChanged();
  };

  // The one place a decline is asked for: the dialog confirms it and takes a reason.
  const requestDecline = () => {
    setErr(null);
    setAskDecline(true);
  };

  const accept = async (passphrase: string) => {
    setErr(null);
    try {
      await acceptMsigInvite(tempId, passphrase);
      setAskPass(false);
      onChanged();
      if (manual) navigate(`/wallet/shared/${encodeURIComponent(tempId)}#coordination`);
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setAskPass(false);
      setErr(apiError(e, 'Could not accept the invitation'));
    }
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2 flex-wrap">
        <button
          type="button"
          onClick={requestDecline}
          className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm"
        >
          Decline
        </button>
        <button
          type="button"
          onClick={() => setAskPass(true)}
          className="px-3 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm inline-flex items-center gap-2"
        >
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
      {askDecline && (
        <DeclineModal
          title="Decline this invitation?"
          body={`This ends the setup of ${label} for everyone. ${inviter} would have to start again. Nothing is shared and no account is created.`}
          recipient={inviter}
          confirmLabel="Decline invitation"
          onDecline={decline}
          onClose={() => setAskDecline(false)}
        />
      )}
    </div>
  );
};
