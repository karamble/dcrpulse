# Shared Wallets

A shared wallet is held by several members together: any m of its n
keys can spend it. The members coordinate over Bison Relay private
messages. Invitations, keys and payment approvals all travel over the
encrypted connection you already have with your contacts; no server, no
email, no files to pass around. A wallet can instead opt into manual
coordination at creation, where the same messages are carried by the
members themselves - see the transports section.

A shared wallet is not one address but a ladder of them: every
participant contributes the extended public key of a dedicated account,
and address i is the m-of-n script over everyone's key at index i. The
wallet hands out a fresh address per payer, sends change to addresses of
its own, and no address ever needs to be reused.

## Using them

### Finding your shared wallets

The Shared Wallets entry in the wallet sidebar opens the list. A count
next to it says how many things wait for you: an invitation to answer,
a key set to check, or a payment request to approve. The list groups
the shared wallets of the active wallet into Needs you, Active and
Setting up. Setups that ended (declined, cancelled or expired) fold
away under Ended; each can be cleared from the list and brought back
with Show cleared.

A payment request waiting for your approval, or an invitation to the
active wallet, also shows as a card in the bottom-right corner of every
page: who asks, the shared wallet, and for a request the amount it pays
out and, over Bison Relay, when your answer is due. Review opens the
shared wallet, where you approve or decline with the full summary in
front of you; the card itself never approves anything. Later hides the
card until something new arrives, for as long as the browser tab stays
open.

Shared-wallet events also appear in the Alerts center: an invitation,
a setup step that waits for you, a wallet that is ready, a payment
request to approve, a payment of yours that was sent or failed, a
payment or request that expired, and a request withdrawn before you
answered it. Each links to its shared wallet. Settings, Alerts switches
the Shared wallets category off like any other.

### Creating one

Creating a shared wallet takes three steps: a name and how the wallet
coordinates; the Bison Relay contacts who hold the other keys (or their
names, on a manually coordinated wallet); and how many of the members
must sign each payment, with a review. The wizard warns when one member
could spend alone and when every member must sign, since then a single
lost key locks the funds. Creating or accepting asks for your wallet
passphrase once: it creates a dedicated account in your wallet, and
only that account's extended public key is shared with your cosigners.
Your other accounts stay private. Declining an invitation costs nothing
and shares nothing, but ends the setup for everyone; the decline can
carry a reason for the member who invited you.

### Following the setup

The shared wallet's page shows the setup step by step for your role and
names the members each open step waits for. Until you have signed the
key set, a setup that stalls ends by itself eight days after it began
(31 days on a manually coordinated wallet), and the page says by when.

Once everyone has joined, the member who created the wallet checks each
cosigner's key and signs the key set. Every cosigner then sees the
key set's 16-word fingerprint. Compare the words with every other
member, by call or in person and not through the member who created
the wallet, tick that you did, and confirm. The words are the same on
every member's screen for the same key set, are not a seed, and stay
on the page afterwards so they can be read out to a cosigner who is
still comparing.

On a manually coordinated wallet nothing travels by itself: the
wallet's Coordination card lists every message waiting to be handed
over and what you wait for from whom, and everything cosigners hand
back is imported there. An invitation received out of band is imported
from the shared wallets page.

### Receiving

Receive addresses appear once every member has confirmed the key set.
The Receive card shows the current address and hands out the next one
on demand; a fresh address per payer keeps deposits apart. The wallet
refuses to run more than a full window of unpaid addresses ahead (see
the gap rules below), and new ones unlock as earlier ones receive
funds.

### Paying

Fill in the destination and amount, or sweep everything not already
committed to another payment with Send all. Before you sign, the page
shows the payment's fee and the total it takes from the shared funds.
Choose which cosigners to ask and in what order, extra ones serving as
backups, and on Bison Relay how long each has to answer (15 minutes, 1
hour or 6 hours; at most 6 hours, so the request can still reach the
next cosigners before it expires), then sign. The payment request goes
to one cosigner at a time: the next is asked only when one declines or
its window closes, which dcrpulse checks every minute.

A cosigner approving a request sees what it signs: who asked, every
address in full with its amount, the change back to the wallet, the fee,
the total taken from the shared funds, and whether this approval
completes the payment. Each cosigner checks the request against its own
wallet first, and change back to the wallet is recognized by each
cosigner independently. An approval goes back to the member who asked,
whose dcrpulse sends the payment to the network once enough members have
signed. A cosigner may decline instead, with a reason, and the request
moves on to the next cosigner. The member who asked can cancel the
payment, which withdraws it from every cosigner holding it.

A payment request expires 288 blocks after it is created, about a day
on mainnet; one that has not collected enough signatures by then has to
be created again. The deadline belongs to the request, kept by every
member's dcrpulse, not to the transaction: a transaction with an expiry
height locks all of its coins, the recipients' and the change, for 256
blocks, so a payment from a shared wallet is spendable as soon as it
confirms, like any other. If the network refuses to take a signed
payment, its card says why, and Send now tries again. Shared wallets
make plain payments to regular Ds and Dc addresses only.

### History

Each shared wallet lists its deposits and sent payments, newest first,
read from your own wallet's records of the shared addresses, so the
history works on a full node and in SPV mode alike. A payment shows its
recipients, the change back to the wallet, the fee and its
confirmations, who proposed it, and who signed it, which is read from
the transaction's own signatures and checked against the members' keys.
It also says what you did: proposed it, approved it, or were not asked
because enough members had already signed. A member who was not asked
still sees the whole payment here. The Payments list keeps only the
requests still in progress and those that ended without being sent.
With a full node the transaction links to the block explorer; in SPV
mode, which has no explorer, its ID can be copied.

### Backup and restore

Download the backup card for each shared wallet and keep it with your
seed backup; the shared wallet's page reminds you until you have. The
card holds the key set and every member's signature over it. It holds
no seed and cannot spend, but anyone who has it can see the wallet's
balance and history on the chain. Your seed alone cannot recover a
shared wallet, because the key set lives outside the seed.

To restore, use Restore on the shared wallets page and pick the card. When the card's dedicated account does not exist in
this wallet yet, the wallet passphrase recreates it. The restored
wallet opens at once and says so while the chain is searched for its
payments.

The rest of this document specifies the message format, the derivation,
the two protocols carried over it, and the guarantees each side
enforces. It is normative for interoperating implementations. The
screens call a round a setup, the roster the key set and a broadcast
payment sent; the sections below keep the protocol's names.

## Envelope

One coordination message occupies one whole private message body:

```
--msig[v=1,mid=<hex>,exp=<unixsecs>]--<base64(payload)>
```

Rules:

- The body must match the envelope exactly, from first character to last.
  A message that merely contains an envelope is chat, not protocol.
- `v` is the envelope version. A receiver that does not implement the
  version ignores the frame. Unknown `k=v` header keys are tolerated so
  later versions can add fields without breaking older nodes.
- `mid` is 1 to 32 lowercase hex characters, unique per frame. It is the
  idempotency key: a receiver that has already processed a mid ignores
  the repeat. Implementations emit 16 hex characters.
- `exp` is the unix second after which the frame is void. Receivers drop
  expired frames without journaling them, allowing 300 seconds of clock
  skew, and refuse a frame whose `exp` lies more than 30 days (plus the
  same skew) ahead, the longest lifetime a sender gives a frame. That
  bound lets a receiver forget a processed mid after 30 days. Bison
  Relay queues undelivered messages for about seven days, so a frame can
  legitimately arrive long after it was sent.
- The payload is base64 of a JSON object. The alphabet is restricted to
  base64 characters plus whitespace so a payload can never smuggle a
  second envelope.
- Frames are single part. Payloads are capped at 256 KiB, far below the
  1 MiB private message floor.

brclientd recognizes envelopes, keeps them out of chat history and
notification badges, refuses content-filter rules that would match them,
and serves them back for replay at `GET /msig/history`. It does not parse
payloads: the protocol lives entirely in the dashboard.

## Derivation

The derivation scheme is named `dcrpulse-msig-hd-1` and consists of, in
full:

- Each participant's contribution is a dcrwallet ACCOUNT extended public
  key (the dedicated account created for the round).
- The child key of participant p at branch b, index i is
  `xpub_p / b / i` using dcrd hdkeychain's `Child` derivation - the same
  calls dcrwallet's address manager makes, so the wallet can always sign
  for the derived keys once its branch index covers them.
- Branch 0 receives; branch 1 takes change.
- Address (b, i) is the P2SH of `OP_m <keys...> OP_n OP_CHECKMULTISIG`
  over the LEXICOGRAPHICALLY SORTED serialized compressed child keys at
  (b, i). Sorting is per index: the key order may differ between
  indices, and the roster's canonical xpub order (ascending strings,
  used for identity and duplicate rejection on the wire) is independent
  of any index's key order.
- Index i on branch b is SKIPPED if and only if child derivation fails
  for any roster xpub (hdkeychain's invalid-child case, odds ~2^-127).
  Every participant computes over the identical xpub set, so skipping is
  deterministic; cursors count raw indices, holes included.
- The wallet's identity - `walletId` on the wire and the record's
  address - is the address at the smallest non-skipped external index.

Anything that changes any of the above is a NEW scheme with a new name,
never an amendment: deriving a card's ladder any other way rebuilds the
wrong wallet. Backup cards record the scheme name and restores refuse
schemes they do not implement.

### Gap windows

`GapExt = 20` (external) and `GapInt = 10` (internal) are protocol
constants. Every member keeps at least `[0, maxKnownUsedIndex + Gap)` of
each branch imported into its wallet (dcrwallet has no account notion
for multisig scripts, so each derived script is individually imported
and watched), and syncs its own account's branch indices at least as
far, so any imported index is also signable.

No member hands out an index at or beyond `localLastUsed + Gap` - the
receive UI surfaces the refusal. This bound is what keeps every member's
imported window covering every address any member can legally disclose.
Two members handing out addresses concurrently may mint the same index;
that is only address reuse between two payers, never a loss of funds.

Imports come in two classes. Pre-use imports (the activation batch and
the top-ups that precede handing out a receive or change address) happen
before the address is ever revealed, so they need no rescan. Imports
forced by OBSERVATION - chain usage at the window's edge caused by a
peer, a restore, or a payment request naming an index this node has not
imported yet - may postdate the funding they need to see, so they are
followed by one deferred wallet rescan bounded by the wallet's creation
height.

## Message types

Every payload carries `type`, and handshake messages carry `ver: 2`.
Handshake messages carry `tempId`, which is the mid of the invite that
opened the round. Messages after activation carry `walletId`, the
external index-0 address. Receivers ignore unknown fields, and ignore
unknown types after journaling their mid.

| Type | From | Fields | TTL |
|---|---|---|---|
| `invite` | initiator | ver, tempId, label, m, n, network, xpub, peers, attest | 7 d |
| `accept` | cosigner | ver, tempId, xpub, attest | 7 d |
| `decline` | cosigner | tempId, reason | 7 d |
| `roster` | initiator | ver, tempId, label, m, n, network, xpubs, address, peers, attest | 7 d |
| `ready` | cosigner | tempId, walletId, attest | 7 d |
| `attest_set` | initiator | tempId, walletId, attests | 7 d |
| `invite_cancel` | initiator | tempId | 7 d |
| `sign_req` | proposer | walletId, txid, rawTx, note, sigsHave | 24 h default |
| `sig` | cosigner | walletId, txid, rawTx | 7 d |
| `sig_decline` | cosigner | walletId, txid, reason | 7 d |
| `broadcast` | proposer | walletId, txid | 7 d |
| `abort` | proposer | walletId, txid, reason | 7 d |

`attest` is one signature in each case: the initiator's proof on an `invite`,
proof of possession on an `accept`, the initiator's commitment to the roster on
a `roster`, and the cosigner's on a `ready`. `attest_set` carries the whole set instead, in `attests`.

Extended public keys travel in their standard base58 encoding and must
be public-only. The roster's `xpubs` list is canonical: exactly n keys
in strictly ascending string order, which doubles as duplicate
rejection. The roster's optional `peers` list carries one
`{uid, nick, xpub}` tuple per invitee so every cosigner learns the full
membership, not only the initiator it heard the invite from. The
tuples are never key material: funds stay bound to the xpubs and
signatures verify per key, so a wrong identity mapping cannot redirect
a payment. On Bison Relay the roster must name exactly one holder for
every key but the initiator's, and the pairs are part of what every
participant signs in its cosigner attestation before the wallet can
receive funds (see "Cosigner attestation" below). On the manual
transport receivers discard the sender-local ids entirely and mint
their own. Schemes are capped at 8 participants - the network itself
allows more, but the serial signing relay becomes impractical first.
A handshake frame carrying both the historical single-key
fields and the extended-key fields is invalid - receivers must reject
it rather than guess, so one frame can never mean different wallets to
different builds. Amounts, where present, are in atoms. Handshake
lifetimes match the relay server's queueing horizon; only `sign_req` is
deliberately short, so a stale approval prompt dies once the proposer
has moved on.

## Handshake

The initiator is the hub. Cosigners need a Bison Relay connection to the
initiator only, not to each other.

1. The initiator creates its dedicated account, records the round and
   sends `invite` with the account's xpub to each participant, each
   under its own message id. The invite carries a signature by that key
   naming the identity it is sent from, so a copy forwarded by anyone
   else is dropped. It also names who else is being invited, so an
   invitee can see the membership it is being asked to join.
2. A participant answers `accept` with its own freshly created account's
   xpub and a signature proving it holds that key, or `decline`. The
   proof names the initiator it answers and the participant itself, so
   an accept relayed by anyone else, or meant for another initiator,
   fails the round. The account is created only on acceptance, so
   declining costs nothing. An xpub already present in the round fails
   it: two participants on one key would collapse the threshold. An
   accept without the proof fails the round rather than settling on a
   key nobody demonstrably has.
3. Once every participant has accepted, the initiator sorts the xpub set
   and derives the wallet id, then stops. Nothing is imported or
   announced until the initiator reviews the cosigners and signs the key
   set, which needs the wallet passphrase and therefore a person. That
   signature releases the `roster`, which carries it.
4. Each cosigner independently verifies the roster: the m, n, network
   and label must match the invite; its own xpub and the initiator's
   must be present; the wallet id must re-derive byte-identically from
   the xpub set; every other key must have exactly one named holder,
   no identity named twice, and its own key must be named under its own
   identity; and the initiator's signature over it must check out.
   Any mismatch fails the round permanently. On success it records the
   peer tuples and stops, waiting for its own holder to confirm the
   cosigners and sign, which sends `ready` with that signature.
5. When every `ready` has arrived the initiator is active and fans out
   `attest_set`, the collected signatures. A cosigner verifies the set
   against its own roster digest, requiring one valid signature per key,
   and only then imports its windows and becomes active. The set proves
   itself, so a cosigner takes it from any member of the round, and each
   cosigner that turns active passes it on to the other cosigners: an
   initiator that withholds it from one member cannot strand that
   member. A cosigner records the chain height at which it verified the
   roster as the wallet's creation height - no address exists before
   every member confirmed - and rescans from there when it activates,
   so funds paid in between are found.

A cosigner that has verified a roster holds that roster. It accepts a
byte-identical one again purely to fill in missing peer identities and,
once it has confirmed, to re-answer a lost `ready`; a different key set
fails the round rather than replacing it, because the signatures the
round has already collected cover the first one. Membership never
changes from the moment a roster verifies. An active wallet is the one
exception to failing: it may hold funds, so a contradicting roster is
ignored rather than allowed to end it.

### Cosigner attestation

Step 2's proof and steps 3 to 5's signatures are the same primitive:
each participant signs with child (0,0) of its own account xpub, the one
key every other participant can derive from the roster alone. Signatures
are dcrwallet `signmessage` compact signatures for a compressed key, so
`dcrctl verifymessage` checks them out of band. The signed roster string
covers the network, the round, the threshold, the derived address and
each key paired with the Bison Relay identity said to hold it, ordered
by key. Every member checks the pair naming itself before it signs, so
in a roster everyone signed, each pairing was confirmed by that key's
holder. On the manual transport there are no shared identities and the
pairs carry none; there the person you hand frames to is the identity.

The guarantee is exactly this: **every key in the roster is held by
someone who signed off on this exact key set and these holders.** That
closes a roster seeded with a key nobody holds, a roster that lifts a
third party's published xpub without their involvement, a split view
where different cosigners are shown different key sets, and tampering
or relaying by anyone holding no key in the roster.

It does **not** prove the holders are distinct people, and it does not
close a roster whose other slots are keys the initiator controls
outright - those sign happily, under whatever identities the initiator
names. Only comparing the key-set fingerprint with each cosigner, over a
channel that does not pass through the initiator, closes that one. The
fingerprint is 16 words of the PGP word list over the signed roster
string (128 bits, so no two rosters can be ground to the same words).
The words are not a seed and restore nothing. The confirmation step
shows them to prompt exactly that comparison, and the wallet hands out
no receive address until it is done.

A decline, a cancel or an expiry fails the round. A cancel counts only
before the roster arrives, and a round expires after eight days unless
this member has already confirmed it: a member that signed may have made
the wallet live for everyone else, so it never fails by clock. Restarting means a new
round with a new tempId and a new dedicated account; accounts are never
reused across rounds. dcrwallet accounts are permanent, so a failed
round leaves an empty account behind, and a wallet can hold at most on
the order of a hundred unfunded accounts.

## Spending

Any member may propose. The proposer is the hub for that payment.

1. The proposer selects unspent outputs across the imported ladder,
   builds the transaction with change paying the next internal index,
   but never one past the last used index plus the internal gap: past
   that it reuses the window's last index rather than an address the
   other members do not watch. The transaction carries no expiry height,
   and a random number in its first input's sequence field, which
   version 1 transactions give no meaning, so every request is its own
   transaction. The request ends 288 blocks past the tip (about 24
   hours); that deadline travels with the request. The proposer signs
   with its own account and
   records the payment keyed by the transaction id; only then is the
   change index reserved, so a payment that fails before it uses none
   up.
2. `sign_req` goes to the first cosigner in a user-chosen queue that must
   hold at least m-1 entries.
3. The receiving cosigner verifies independently and never trusts the
   sender's summary: the transaction id must match the transaction,
   every input must be a current unspent output of the ladder in this
   node's own view (txid, index and tree), existing signatures must
   verify per input against the keys at that input's index, and the fee
   must lie between the relay floor and ten times it. The request's
   deadline must lie no sooner than the next block and no later than 288
   blocks (plus 12 for tip differences) past this node's tip. Only a plain
   payment is signed: a version 1 regular transaction, never a stake or
   treasury transaction, with no lock time, no expiry height, distinct
   inputs, and outputs
   of script version 0 paying pubkey-hash (Ds) or script-hash (Dc)
   addresses above the dust limit. The proposer applies the same rule
   before sending, and the cosigner re-checks it when signing. Recipients
   are classified, not vetoed: a script-hash output paying a derived
   internal address within the verifier's own window is labeled change;
   every other output is shown to the human as a recipient for approval,
   next to what the payment takes from the shared funds. A request
   naming an index this node has not imported yet triggers one window
   top-up and deferred rescan before the request is declined. Failures
   produce an immediate `sig_decline` carrying the reason, so the
   proposer's relay advances at once; so does a request for a payment
   this node already settled.
4. An approving cosigner syncs its branch indices through the imported
   window (the wallet only signs with keys its address manager has
   seen), signs with its dedicated account and returns `sig`.
5. The proposer verifies the returned transaction: identical transaction
   id, and a strictly larger set of PARTICIPANTS whose signatures are
   present on every input - signatures attribute per input against that
   index's keys, and a participant only counts once it has signed all of
   them. It then relays to the next cosigner automatically, with no
   human action and no unlock at the hub.
6. At m participants the proposer broadcasts and sends `broadcast` to
   every member, including those never asked to sign. The notice is not
   trusted: a member's record only turns broadcast once its own wallet
   has seen the transaction, and the periodic sweep settles records to
   confirmed or superseded from the local chain view alone.

Because Decred computes the transaction id over the prefix only, the id
is fixed at construction and unchanged by signing. A single id comparison
therefore proves inputs, outputs, lock time and expiry are untouched;
only signature scripts may differ between hops.

### Timeouts, conflicts and races

- Each hop carries a deadline of 15 minutes to 6 hours. The proposer
  checks its open hops every minute; once a deadline passes it marks
  the hop and moves to the next candidate. A queue that
  runs out fails the payment; the proposer can then re-route to other
  cosigners with a new request.
- A request lives 288 blocks. Once the chain reaches its deadline every
  node retires the payment as expired and frees its inputs, unless it
  has already been sent, and the proposer never sends it after that. The
  manual transport has no hop deadlines, but the same lifetime: a
  hand-carried request must complete within the day.
- When the proposer cancels a payment, its queue runs out or its
  deadline passes, it sends `abort` to every member, not only the ones
  the request reached. A cosigner retires its copy, waiting or already
  signed, on an `abort` from the member who sent the request, and from
  no one else; a cosigner whose signature is on it passes the news on to
  every member. A member that never held the request keeps a marker, so
  it refuses that exact transaction if it is ever asked to sign it.
- A retry of a payment that failed builds a new transaction id, so
  cosigners never mistake it for the old one.
- A proposer will not build two payments spending the same output.
  Cosigners auto-decline requests that collide with a payment already
  live locally.
- Every node marks a payment superseded when its inputs leave the unspent
  set under a different transaction id, and confirmed once its own
  wallet sees the payment's transaction mined. Cross-member races
  resolve on chain: only one transaction reaching m signatures can spend
  a given output.

## Durability

- Frames are written to an outbox before their first send and resent
  byte-identically until the relay accepts them, so a crash between a
  state change and a send never loses a message. Receiver mid journals
  make the resends harmless.
- Live delivery rides a notification stream that is a hint only. The
  reliable path is replay from `GET /msig/history`, which the dashboard
  runs at startup, after every wallet switch, on a periodic sweep and on
  manual refresh.
- Each dcrpulse wallet has its own Bison Relay identity, so shared wallet
  membership is per wallet. Frames addressed to a record whose wallet is
  not active are persisted and surfaced as "switch to that wallet";
  steps that need wallet keys - activation, ladder imports, window
  top-ups - resume automatically after the switch. A rescan a shared
  wallet needs is recorded until a rescan that started after the request
  has run to its end, so one lost to a restart or an error is asked for
  again; a request made while another rescan runs always gets its own
  pass. Frames a wallet sends while it is not active wait in its outbox,
  and the signing deadlines of its payments do not run out, until it is
  active again: only the active wallet's Bison Relay identity is online.
- A contact may hold at most 3 open invites to a wallet, and a wallet at
  most 20 in total; further invites are dropped. An invite that was
  never accepted is deleted 7 days after it ended, declined, cancelled
  or expired; it holds no keys and no account.

## Registry and backup

Records persist per wallet in `msig.json` beside the wallet's config:
the xpub roster, this wallet's dedicated account number and xpub, the
per-branch cursors (next index to hand out, imported-through, last used
on chain), the creation height, peer states, payments and the mid
journal. A build refuses to open an `msig.json` written by a newer
schema: saving would silently strip the newer fields. Downgrading past
this version therefore destroys ladder state - keep backup cards.

The wallet database holds the imported scripts but cannot enumerate
them, name cosigners or survive a seed restore, which is why the
registry exists. A backup card exports one record without device-local
data or payments, stamped with its `cardVersion` (3), its
`derivationScheme` and the `coinType` the wallet derived its key under.
Only a wallet every member confirmed can be exported. A restore first
checks the card: it refuses while the wallet is still discovering its
accounts, refuses a card from another coin type (that seed can never
derive the card's key), and re-verifies every member's signature over
the card's key set and holders, so a card altered by anyone is refused.
The restored record's roster digest, and with it the key-set
fingerprint, is recomputed rather than taken from the card. Restoring
then proves ownership by extended-key equality - the same seed always
derives the same account xpub - locating the account by scanning every
seed account of the wallet, which survives renames and renumbering. Only when
no account matches (a fresh wallet from the same seed) are accounts
recreated sequentially up to the card's number, which requires the
wallet passphrase; an xpub mismatch after recreation means the wrong
seed and fails the restore. The ladder windows are then re-imported and
one deferred rescan bounded by the recorded creation height recovers the
history. Cursors on a stale card only widen the initial window; later
usage is rediscovered from the chain: once the rescan has run, every
address the wallet saw paid, spent or not (dcrwallet's own history,
`getreceivedbyaddress`), counts as used, the window grows a gap past
the last one, and a further rescan follows until a full gap is unused.

Sequential recreation is bounded by dcrwallet's unused-account gap
limit: the wallet refuses a new account while the last 10 accounts have
no transaction history, and a dedicated shared-wallet account never
gains history of its own (funds live on the imported script addresses).
A card whose account number lies more than 10 past the wallet's last
account is therefore refused up front, before the passphrase is asked
for. Recover the seed's used accounts first - a full seed restore with
account discovery - and import the card again; restoring other backup
cards does not help, because their accounts stay unused too.

### Recovering without dcrpulse

The card plus the seed are sufficient to recover funds with generic
tools; the seed alone recovers NOTHING, because the roster's xpubs exist
only in the card. The procedure is the derivation section verbatim:
recreate the account (its number is on the card), verify its xpub
matches the card's, derive every participant's child key per index,
build the sorted multisig script, and import or sign for the addresses
that carry funds. Any implementation that follows the named scheme
derives the identical wallet.

## Coordination transports

Each wallet chooses at creation how its frames travel, and both
transports speak the identical wire format.

- **Bison Relay** (default): frames are sent as direct messages between
  KX'd contacts, delivery and replay are automatic, and the relay's
  end-to-end encryption authenticates every sender.
- **Manual**: no frame is ever sent anywhere. Outbound frames wait on
  the wallet's Coordination card as per-cosigner hand-over items -
  copy, file download or QR for small frames - and inbound frames are
  pasted or opened there, attributed by the importer to the cosigner
  who handed them over. Cosigners are local labels with locally minted
  pseudo-identities; the wire carries no identities, so each
  participant's table is private and never needs to match anyone
  else's.

Manual frames are minted with a 30-day envelope lifetime, and exporting
a frame that has passed half of it re-wraps the stored payload with a
fresh expiry (same message id, so duplicates stay harmless). Signing
requests carry no per-cosigner deadlines - a courier cannot be timed
out - so a stalled request is resolved by the humans: decline it,
abort it, or just hand it over again. Rounds that never complete are
failed after 31 days. Hand-over items retire themselves once the
protocol state proves the counterpart acted on them.

## Trust model

On Bison Relay the transport authenticates peers: a frame is accepted
only from the round's initiator, from a member of the named wallet, or
from the cosigner currently holding the baton, as the message type
requires. Because Bison Relay authenticates who delivered a frame, not
who wrote it, the handshake's signatures also name the identities
involved, so a frame passed on by someone else does not verify. On the
manual transport that sender identity comes from the hand-over itself -
whoever gave you the blob is who you attribute it to - while everything
that guards funds stays cryptographic and is verified identically on
both transports. Nothing in a frame is trusted beyond that.
Rosters, wallet ids, scripts, addresses, amounts, fees and signatures
are all recomputed locally - at every index - and a transaction is only
ever signed after it has been verified against this node's own view of
the chain. Broadcast notices are courtesy signals; the local chain view
stays authoritative.

A payment transaction carries no expiry height, so a signature given on
it stays valid on chain until its coins move. dcrpulse keeps the
request's lifetime instead, and every member learns when a request ended
and refuses to sign it afterwards, so an approval given on a withdrawn
or expired request is not completed through another member. What stays
possible is that a member holding a fully signed copy sends it later,
outside dcrpulse, while its coins are unspent; it pays exactly what
enough members approved.

Sharing an account xpub lets every cosigner derive and watch ALL of the
shared wallet's addresses - that is what makes independent verification
possible - and nothing else: the dedicated account exists only for this
wallet, so no personal history is exposed. An invitation necessarily
reveals the initiator's xpub to every invitee, including ones who
decline; the dedicated account contains that disclosure.
