// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId } from 'react';
import { Users, X } from 'lucide-react';
import { Modal } from '../../common/Modal';
import { Alert } from '../../common/Alert';
import { formatDuration } from '../../../utils/date';

// SharedWalletsHelpModal explains what shared wallets are, how a setup and
// a payment go, what the 16 words are, and restoring after a reseed.
export const SharedWalletsHelpModal = ({
  onClose,
  expiry = {},
}: {
  onClose: () => void;
  // expiry is how many blocks a payment request lives and the network's seconds per block.
  expiry?: { blocks?: number; blockSeconds?: number };
}) => {
  const titleId = useId();
  const lifetime = expiry.blocks && expiry.blockSeconds ? formatDuration(expiry.blocks * expiry.blockSeconds) : null;
  return (
    <Modal
      onClose={onClose}
      labelledBy={titleId}
      className="w-full max-w-lg rounded-xl bg-card border border-border/50 shadow-xl max-h-[90vh] overflow-y-auto"
    >
      <div className="flex items-center justify-between p-6 border-b border-border/50">
        <h2 id={titleId} className="text-lg font-semibold flex items-center gap-2">
          <Users className="h-5 w-5 text-primary" />
          About shared wallets
        </h2>
        <button
          onClick={onClose}
          className="text-muted-foreground hover:text-foreground"
          aria-label="Close"
        >
          <X className="h-5 w-5" />
        </button>
      </div>

      <div className="p-6 space-y-4 text-sm">
        <div className="space-y-2">
          <h3 className="font-medium">What a shared wallet is</h3>
          <p className="text-muted-foreground">
            A shared wallet is held together with your cosigners. Every member adds the public key
            of an account made for it, the wallet's addresses come from all of those keys combined,
            and a payment is only sent once enough members have signed it. Unless the wallet needs
            a single signature, no one can spend alone.
          </p>
          <p className="text-muted-foreground">
            Recovery needs two things: this wallet's seed and the shared wallet's backup card. The
            card carries the key set, which the seed alone cannot recover, so download it from the
            wallet's page and keep it safe.
          </p>
        </div>

        <div className="space-y-2">
          <h3 className="font-medium">How it works</h3>
          <ol className="list-decimal pl-5 space-y-1 text-muted-foreground">
            <li>One member creates the shared wallet and invites the cosigners.</li>
            <li>Each cosigner accepts and adds a key of their own.</li>
            <li>The member who created it checks the keys and signs the key set.</li>
            <li>Every cosigner compares the 16-word fingerprint and confirms.</li>
            <li>The wallet is ready to receive.</li>
          </ol>
          <p className="text-muted-foreground">
            To pay, one member creates a payment and signs it. It then goes to the other cosigners
            in turn until enough have approved, and is sent to the network.{' '}
            {lifetime
              ? `A payment request expires about ${lifetime} after it is created.`
              : 'A payment request expires if it does not collect enough signatures in time.'}
          </p>
        </div>

        <div className="space-y-2">
          <h3 className="font-medium">The 16 words</h3>
          <p className="text-muted-foreground">
            They summarise the exact keys and who holds them. Compare them with each cosigner by
            call or in person. They are not a seed.
          </p>
        </div>

        <div className="space-y-2">
          <h3 className="font-medium">Restoring after a reseed</h3>
          <p className="text-muted-foreground">
            Each shared wallet reserves a dedicated account of this wallet.
            Those accounts never show payment history of their own, and the
            wallet software refuses to create a new account while the last 10
            accounts are unused. A restore recreates accounts one by one, so
            a backup card whose account lies more than 10 past this wallet's
            last account cannot be restored yet.
          </p>
          <p className="text-muted-foreground">
            If a restore is refused for this reason, recover the seed's used
            accounts first by restoring the wallet with full account
            discovery, then import the backup card again.
          </p>
        </div>

        <Alert tone="info">
          <span className="font-medium">Good practice:</span> run shared
          wallets in a wallet dedicated to them, and keep at most 10 per
          wallet. Low account numbers restore effortlessly after a reseed;
          import backup cards only after the wallet has finished account
          discovery.
        </Alert>
      </div>
    </Modal>
  );
};
