// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { ArrowDownToLine, ShieldCheck, UserPlus, type LucideIcon } from 'lucide-react';
import { useMsigEvents } from './useMsigEvents';
import { InviteActions } from './InviteActions';
import { MsigPendingItem, getMsigPending } from '../../../services/msigApi';
import { getBisonrelayIdentity } from '../../../services/bisonrelayApi';
import { identityToHex } from '../../../utils/identity';
import { IconTile } from '../../common/IconTile';

const kindIcon: Record<MsigPendingItem['kind'], LucideIcon> = {
  invite: UserPlus,
  activate: ShieldCheck,
  confirm: ShieldCheck,
  resume: ArrowDownToLine,
};

const secondaryButton =
  'px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 whitespace-nowrap';
const primaryButton =
  'px-3 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm inline-flex items-center gap-2 whitespace-nowrap';

// IncomingInviteBanner surfaces what waits on this user across every local
// wallet: invitations to answer, key sets to check, and setups to finish.
export const IncomingInviteBanner = ({ onChanged }: { onChanged: () => void }) => {
  const [items, setItems] = useState<MsigPendingItem[]>([]);

  const load = useCallback(async () => {
    try {
      setItems(await getMsigPending());
    } catch {
      // A daemon hiccup should not blank the page it sits on.
    }
  }, []);

  useMsigEvents(load);

  // The local Bison Relay identity marks this user in an invitation's member
  // list; it is the active wallet's, so only that wallet's invitations use it.
  const [ownUid, setOwnUid] = useState('');
  const wantsIdentity = items.some(
    (i) => i.kind === 'invite' && !i.needsSwitch && i.transport !== 'manual' && (i.proposedPeers?.length ?? 0) > 0,
  );
  useEffect(() => {
    if (!wantsIdentity || ownUid) return;
    getBisonrelayIdentity()
      .then((id) => setOwnUid(identityToHex(id.identity ?? '')))
      .catch(() => {});
  }, [wantsIdentity, ownUid]);

  const changed = () => {
    load();
    onChanged();
  };

  if (items.length === 0) return null;

  return (
    <div className="space-y-3">
      {items.map((item) => {
        const label = <span className="font-semibold">{item.label}</span>;
        const detail = `/wallet/shared/${encodeURIComponent(item.tempId)}`;
        const switchWallet = (
          <Link to="/wallet/select" className={secondaryButton}>
            Switch wallet
          </Link>
        );
        let title: ReactNode;
        let body: ReactNode;
        let action: ReactNode = null;
        switch (item.kind) {
          case 'invite':
            title = (
              <>
                {item.initiatorNick || 'A contact'} invited you to {label}
              </>
            );
            body = (
              <>
                Any {item.m} of {item.n} members can spend.{' '}
                {item.needsSwitch
                  ? `This invitation belongs to wallet ${item.walletName}. Switch to it to answer.`
                  : 'Accepting creates a dedicated account in this wallet and shares only its extended public key.'}
              </>
            );
            action = item.needsSwitch ? (
              switchWallet
            ) : (
              <InviteActions
                tempId={item.tempId}
                label={item.label}
                inviter={item.initiatorNick || 'the sender'}
                manual={item.transport === 'manual'}
                onChanged={changed}
              />
            );
            break;
          case 'activate':
            title = <>Everyone joined {label}</>;
            body = item.needsSwitch
              ? `Switch to wallet ${item.walletName} to check the cosigners' keys and sign the key set.`
              : "Check the cosigners' keys and sign the key set to continue.";
            action = item.needsSwitch ? (
              switchWallet
            ) : (
              <Link to={detail} className={primaryButton}>
                Review and sign
              </Link>
            );
            break;
          case 'confirm':
            title = <>{label} is ready for your check</>;
            body = item.needsSwitch
              ? `Switch to wallet ${item.walletName} to compare the 16-word fingerprint and confirm.`
              : 'Compare the 16-word fingerprint with your cosigners, then confirm.';
            action = item.needsSwitch ? (
              switchWallet
            ) : (
              <Link to={detail} className={primaryButton}>
                Compare and confirm
              </Link>
            );
            break;
          default:
            title = item.needsSwitch ? <>{label} is verified</> : <>Finishing {label}</>;
            body = item.needsSwitch
              ? `Switch to wallet ${item.walletName} to finish setting it up.`
              : 'Importing its addresses. No action needed.';
            action = item.needsSwitch ? switchWallet : null;
        }
        return (
          <div
            key={`${item.walletName}:${item.tempId}`}
            className="p-4 rounded-xl bg-gradient-card border border-primary/30"
          >
            <div className="flex items-start gap-3 flex-wrap">
              <IconTile icon={kindIcon[item.kind] ?? UserPlus} size="sm" />
              <div className="flex-1 min-w-0">
                <p className="font-medium">{title}</p>
                <p className="text-sm text-muted-foreground">{body}</p>
                {/* Who the sender says the other cosigners are. The sender
                    supplies these names, so they are a claim and nothing
                    more; the real check comes before the wallet can be
                    funded. Showing them here at least lets an invitee spot a
                    participant they never agreed to. */}
                {item.kind === 'invite' && (item.proposedPeers?.length ?? 0) > 0 && (
                  <p className="text-sm text-muted-foreground mt-1">
                    Says the cosigners are:{' '}
                    <span className="text-foreground">
                      {item.proposedPeers
                        ?.map((p) =>
                          !item.needsSwitch && ownUid && p.uid && identityToHex(p.uid) === ownUid
                            ? 'you'
                            : p.nick || 'unnamed',
                        )
                        .join(', ')}
                    </span>
                    . You will check every cosigner's key before this wallet can receive
                    funds.
                  </p>
                )}
              </div>
              {action}
            </div>
          </div>
        );
      })}
    </div>
  );
};

export default IncomingInviteBanner;
