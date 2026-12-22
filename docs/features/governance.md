# Governance

The **Governance** area lets you take part in Decred's on-chain and off-chain decision making directly from your wallet: voting on consensus rule changes, setting treasury-spend policies, and reading and voting on Politeia proposals.

## Overview

Decred is governed by its stakeholders. Anyone who buys tickets gains the right to vote on three separate decision tracks, and dcrpulse exposes all three from one place:

- **Consensus voting** - vote on proposed changes to Decred's consensus rules (agendas) during an active voting deployment.
- **Treasury** - set how your wallet votes on Treasury Spend (TSpend) transactions that pay out of the on-chain treasury.
- **Politeia proposals** - browse, read, and vote on off-chain funding and policy proposals from proposals.decred.org.

dcrpulse presents these in two separate places:

**Wallet governance area** (`/wallet/governance`)
- Reached by opening the wallet and selecting **Governance** in the wallet navigation.
- Three sub-tabs: **Consensus**, **Treasury**, **Proposals**, plus a proposal detail view.
- This is where you cast or change votes. All vote and policy changes require your wallet passphrase.

**Treasury monitor** (`/treasury`)
- A standalone, node-level page for watching the treasury: current balance, runway, measured inflow and outflow, balance-over-time chart, payment history, active treasury votes, the DCP-0013 spend limit, and refresh buttons that read new payments and flows from the chain.
- Read-only with respect to voting - it shows what the network is doing but does not cast votes itself.

---

## Wallet Governance Area

**Access**: Open your wallet, then select **Governance**. The page opens on the **Consensus** tab by default.

The three tabs share a common pattern:

- Lists refresh automatically (consensus and treasury policy tabs poll every 30 seconds).
- Any action that changes a vote or policy opens a **passphrase modal** - the wallet is unlocked briefly to write the change, then re-locked.
- Errors from the daemons (dcrd / dcrwallet) are surfaced as-is so you can see exactly what went wrong.

### 1. Consensus Tab

The **Consensus** tab shows the consensus agendas that are part of the current voting deployment, joined with the choice your wallet is currently set to cast.

**Data source**: Agendas come from dcrd's `getvoteinfo`, so the list reflects the live state of the network. Your wallet's per-agenda choice is read back from dcrwallet.

**When there are no agendas**

Decred only proposes new consensus rule changes when a deployment is scheduled. Outside of those windows the tab shows:

```
No active consensus agendas right now. Decred only proposes new
rule changes when there's a deployment scheduled; check back later.
```

**What each agenda shows**

For every agenda in the deployment:

- **Agenda ID** - the short identifier (e.g. the DCP being voted on).
- **Description** - a plain-language summary of the rule change.
- **Status badge** - the agenda's stage in the deployment:
  - **defined** - declared but not yet open for voting
  - **started** - voting is open
  - **lockedin** - the threshold was met and the change is queued to activate
  - **active** - the change passed and is in force
  - **failed** - the agenda did not pass
- **Vote tally**, once any votes are counted - the approval percentage of the yes and no votes, whether quorum is met (yes-plus-no votes cast versus the quorum requirement), a yes/no split bar, and the total votes cast, marked **(still counting)** while the vote is open. Each choice card also carries its own vote count and share.

An agenda that is still being voted on carries its counts inline from `getvoteinfo`. A settled agenda has to be reconstructed from the blocks it was voted in, so its tally is fetched only when the card scrolls into view and shows **Counting votes...** while that runs.

**Setting your vote choice**

Each agenda lists its available choices (for example **abstain**, **yes**, **no**) as selectable cards. The choice your wallet is currently set to is marked **current choice**. Choices are selectable only while the agenda's vote is upcoming or in progress (status **defined** or **started**); a settled agenda keeps its tallies and your recorded choice visible, but is read-only.

1. Click a choice card.
2. A **Confirm Agenda Vote Choice** passphrase modal appears.
3. Enter your wallet passphrase and confirm.
4. The choice is written to dcrwallet and the list refreshes to show the new current choice.

Your tickets then vote with this choice automatically as they are called to vote. You can change the choice at any time while the agenda is still open; the most recent choice is what your tickets will cast.

**API**: `GET /api/wallet/governance/agendas`, `GET /api/wallet/governance/agendas/{id}/votes` (per-agenda tally), `POST /api/wallet/governance/agendas/set`

---

### 2. Treasury Tab

The **Treasury** tab controls how your wallet votes on **Treasury Spend (TSpend)** transactions - payouts from Decred's on-chain treasury. Unlike Politeia proposals, TSpend voting is handled by your wallet automatically according to the policies you set here; there is no per-event "cast vote" button. When a TSpend appears, your tickets vote according to the matching policy.

There are two levels of policy, shown as two cards.

#### Politeia Keys

A **blanket policy** that applies to every future TSpend signed by a given Politeia treasury key.

- Each sanctioned treasury key is listed by its public key.
- For each key you can set **Approve** (yes), **Reject** (no), or **Abstain**.
- The default, when no policy is set, is **abstain**.
- These keys are the standing signers, so a key-level policy is a standing instruction for all spends they authorize.

Per-TSpend overrides (below) take precedence over the key policy for individual spends.

#### TSpend Overrides

A **per-hash policy** that overrides the matching key policy for one specific TSpend.

- Lists TSpends the wallet currently knows about. The wallet only knows about a TSpend it has actually observed in the mempool or in a mined block, so this list can be empty:

  ```
  No TSpends currently tracked. The wallet only knows about TSpends
  it has observed in the mempool or in mined blocks.
  ```

- Each tracked TSpend shows its transaction hash (linked to the explorer), and where available its **requested amount** in DCR and **expiry block**.
- Set **Approve** / **Reject** / **Abstain** per TSpend to override the key-level default for just that spend.

**Setting a policy**

1. Click **Approve**, **Reject**, or **Abstain** on a key card or a TSpend card.
2. A **Confirm Treasury Policy Change** passphrase modal appears.
3. Enter your wallet passphrase and confirm.
4. The policy is saved to dcrwallet and the cards refresh.

> Note: the key-policy list and the TSpend list are fetched independently. A transient outage of the wallet's voting service can hide the TSpend overrides while still showing the sanctioned key cards above.

**API**:
- `GET /api/wallet/governance/treasury/keys`, `POST /api/wallet/governance/treasury/keys/set`
- `GET /api/wallet/governance/treasury/tspends`, `POST /api/wallet/governance/treasury/tspends/set`

---

### 3. Proposals Tab

The **Proposals** tab is a reader and voting client for **Politeia**, Decred's off-chain proposal system at proposals.decred.org.

#### Politeia must be enabled

Politeia data is fetched from an external server, so it is gated behind a privacy toggle. When the toggle is off, the tab shows:

```
Politeia is disabled in Settings

Enable the Politeia external-request toggle to fetch off-chain
proposals from proposals.decred.org.
```

with a link to **Privacy & Security settings**. Enable the Politeia external-request toggle there to use this tab. The **finished** and **abandoned** filters still list the proposals archived on the dashboard (see [The proposal archive](#the-proposal-archive)), since reading them asks no outside server.

#### Browsing proposals

When enabled, the tab lists proposals with:

- **Title** and **author**.
- **Token** - the proposal's Politeia identifier (shown truncated).
- **Vote status badge**:
  - **authorized** / **unauthorized** - pre-vote states
  - **started** - voting is open
  - **approved** - passed
  - **rejected** - did not pass
  - **finished** - the vote ended without an approved or rejected outcome, as a multiple-choice vote does
  - **ineligible** - abandoned or censored before a vote
- **archived** - the proposal is kept on the dashboard with its signatures verified.
- **Blocks left** - for proposals in active voting.
- A **vote results bar** (yes / no / abstain split, cast vs. eligible tickets, and whether quorum is reached) for proposals where voting has begun.
- **you voted: X** - shown when your wallet has already voted on a proposal (see the local cache below).

**Filtering**

A status filter narrows the list. The buckets are **voting**, **pre-vote**, **finished** (approved, rejected and finished votes), and **abandoned** (ineligible proposals). There is no "all" bucket: each filter fetches only its own statuses. The tab opens on **voting** so active votes are front and center.

**Refreshing**

The proposals list is cached on the backend so the external server is not hit on every page load. A **Refresh** button forces a re-fetch, subject to a cooldown:

- The button shows **updated X ago** and, while cooling down, **Refresh in Xm** with a live countdown.
- If you refresh during the cooldown the server returns a 429 and the countdown re-syncs to match the server.

**Loading more**

The list holds one page of proposals per status bucket. When the server reports that more exist, a **Load more proposals** button sits at the bottom of the list; it fetches the next page for the filter you are on and extends the list in place.

#### Proposal detail view

Clicking a proposal opens its detail page (`/wallet/governance/proposals/:token`), which is also cached per proposal with its own refresh + cooldown. It shows:

- **Title, author, and full token**, plus a **View on Politeia** link to the original record.
- **Status, end block, blocks left, and eligible ticket count.**
- The **vote results bar** when voting is active.
- **Description** - the proposal body, rendered from Politeia's markdown. Embedded images are not loaded; the page links out to Politeia for the original visuals and formatting.
- **Cast your vote** section (only while the proposal is in **voting**) - opens the vote modal.
- **Discussion** - the Politeia comment thread, rendered as a reply tree with up/down vote counts and a net score per comment. Deleted comments are shown as removed rather than dropped.
- **Signatures** and **Votes** - for an archived proposal; see below.

#### The proposal archive

Finished proposals no longer change on Politeia, so dcrpulse keeps them on the dashboard's data volume (`politeia/<token>.json`) and reads them from there. The archive answers while Politeia is switched off in Settings or does not respond.

**What goes in.** Opening or refreshing a finished proposal (approved, rejected, finished or ineligible) while Politeia answers fetches all of it: the full record with its images, the comments, the vote authorization and vote start, and the billing status changes. Every signature is checked before anything is stored:

- the **text** against the Politeia server key pinned in dcrpulse (`a3a3b37951a1dd5de6ab2a35e19e266b6df2daad39aad4c2da04034ca95672f5`), over the merkle root of every file, images included;
- the signature over the same root by the key the record names as its **author**, and each status change;
- each **comment** (new or deleted) with its signer's key and the server's receipt, in a shape Politeia produces: a deleted comment carries no text, only a deleted one has a reason, extra data only as an author update with a title, and no two comments share an ID;
- the **vote authorization**, the admin's **vote start** and the **billing status changes**, each with its receipt.

A record or vote start that fails is not stored at all, and the page says so above the text, showing what Politeia sent. A single comment, authorization or billing change that fails is left out and the rest is kept. Images are used for the check and then dropped; only their digests are kept. A censored proposal has no files left to check, so it is shown as Politeia has it and not archived.

The 115 proposals Politeia moved off its old backend in 2021 lost their author signature, comment signatures and vote records in the move. For those, only the text is archived, signed by today's server.

An approved proposal still takes author updates and replies until its billing is closed or completed, so it is fetched again while Politeia answers and served from the archive otherwise. So is a copy that came from an imported file, whose status is the file's claim. Any other archived proposal is read from the archive; **Refresh** on its page fetches and verifies it again.

**Signatures panel.** An archived proposal's page lists what each signature covers and which key made it, and labels what Politeia reports without signing it: usernames, the vote tally, statuses, dates and comment votes. The tally under the results bar carries the same label. The author key counts as the author's only when the same key authorized the vote, which Politeia accepts only from the record's author and receipts; otherwise the panel says the key is self-asserted.

**Votes.** On an archived proposal whose vote started, **Verify votes** fetches every ballot from Politeia and checks each one in the background, the way Politeia's `politeiaverify` tool does:

- the ticket's signature over the token, ticket and vote bit, and the server's receipt;
- that the ticket is a transaction hash written as dcrd writes it, was in the eligible-ticket list Politeia reports for the vote, and voted once;
- that the vote bit is one of the vote's options;
- that the ballot was signed with the ticket's largest commitment address, read from your own dcrd.

The result is stored with the proposal: how many ballots verified, the count for each option, and each ballot that was not counted with its reason. The page compares that count, option by option, with the tally it shows. **Download votes** then saves the ballots as `<token>-votes.json`, the votes bundle `politeiaverify` reads, so you can check them with Politeia's own tool too. One check runs at a time.

**Export and import.** The **finished** and **abandoned** filters show an archive card with the number of archived proposals:

- **Export** downloads every archived proposal as one JSON file.
- **Import** reads such a file one proposal at a time and verifies each against the pinned server key before storing it; nothing in the file is trusted. An import adds proposals the archive does not hold and replaces only an earlier import; it never replaces a copy the dashboard fetched itself or the shipped snapshot. A date in the file later than the import is set to the import time. Each proposal that fails is listed with its reason, up to the first 1,000. A vote check in the file is not imported. A file may be up to 128 MiB and hold up to 50,000 proposals; a larger upload is refused. A field in the file that this version does not know is skipped.

#### Casting a Politeia vote

Voting is intentionally gated so the heavy work only runs when you ask for it.

1. On a proposal that is in **voting**, click **Vote** (or **View vote** if you have already voted) in the **Cast your vote** section.
2. The **vote modal** opens and computes your eligibility on demand. This is where the wallet fetches the eligible-ticket snapshot from Politeia and works out:
   - how many of **your** tickets are eligible to vote on this proposal,
   - the available vote options, and
   - whether this wallet has **already voted**.
   This snapshot work runs only on opening the modal, never on a plain detail-page view.
3. The modal then shows one of:
   - **You voted "X"** - your wallet already voted; each ticket votes once, so it cannot vote again from this wallet.
   - **None of your tickets are eligible** - you hold no tickets eligible for this vote (the total eligible count is shown for context).
   - A **vote form** - when you have eligible tickets that have not voted.
4. In the vote form, pick a choice (e.g. **yes** / **no** / **abstain**), enter your **wallet passphrase**, and click **Sign & cast**.
5. The ballot is signed and broadcast. The modal reports how many ticket votes were **cast**, how many were **skipped**, and lists any per-ticket errors.

#### politeiavoter mode

The vote form also carries a **politeiavoter mode** checkbox, which trickles the votes out at random times over a window instead of submitting them in one batch. Ticking it reveals two inputs:

- **Spread over (minutes)** - the length of the window. Default **360** (six hours).
- **Bunches** - how many random windows over that period the votes are spread across. Default **1**.

The submit button then reads **Sign & start trickle**. Every eligible vote is signed up front, with the wallet re-locked before the request returns, and a background worker submits them over the window. The modal closes as soon as the worker starts.

A **trickle card** is pinned to the top of the Proposals tab for each run, one per proposal, showing a cast/total progress bar, failed and pending counts, **Finishes in** and **Next in** countdowns, the last error if there was one, and an expandable **Activity** log of the worker's events. **Stop** ends a running trickle; **Dismiss** clears a finished one. While any run is active, a **Trickling N** badge appears in the governance header and links back to the Proposals tab.

> A dashboard restart ends the run. It is safe to start it again afterwards: tickets that already cast are skipped.

#### The local "you voted" cache

After a successful cast - and also whenever the eligibility check discovers your wallet has already voted - dcrpulse records your choice locally in the wallet's config (keyed per network and per wallet). This local "you voted X" cache is what powers the **you voted: X** badges in the list and the **You voted "X"** notices on the detail page and in the modal, without re-deriving it from the chain on every view. The cached choice is layered onto the proposal data when it is served, so it survives restarts and refreshes.

**API**:
- `GET /api/wallet/governance/proposals` (list), `POST /api/wallet/governance/proposals/refresh`
- `GET /api/wallet/governance/proposals/{token}` (detail), `POST /api/wallet/governance/proposals/{token}/refresh`
- `POST /api/wallet/governance/proposals/{token}/vote-eligibility` (compute eligibility on modal open)
- `POST /api/wallet/governance/proposals/load-more` (next page for the current status filter)
- `POST /api/wallet/governance/proposals/cast-vote` (sign + cast ballot)
- `POST /api/wallet/governance/votetrickle/start`, `POST /api/wallet/governance/votetrickle/stop?token=<token>` (start or stop a politeiavoter-mode run)
- `GET /api/wallet/governance/votetrickle/status` (one entry per run), `GET /api/wallet/governance/votetrickle/events` (WebSocket event stream, replaying the last 200 events on connect)
- `GET /api/wallet/governance/archive` (number of archived proposals), `GET /api/wallet/governance/archive/export`, `POST /api/wallet/governance/archive/import` (answers **413** for a file over 128 MiB)
- `POST /api/wallet/governance/proposals/{token}/verify-votes` (start a vote check), `GET` on the same path (its progress), `GET /api/wallet/governance/proposals/{token}/votes` (the checked ballots)

When Politeia is disabled, these endpoints return **503 Service Unavailable**, except where the archive answers: a list holding archived proposals comes back with `offline` set to `disabled` (or `unreachable` when Politeia did not answer), an archived proposal's detail is served, and export, import and the votes download work.

---

## Treasury Monitor

**Access**: Open the **Treasury** page (`/treasury`). This is a node-level monitor, separate from the wallet governance area, and does not require an unlocked wallet.

It reads treasury data straight from dcrd and tracks the historical record locally in your browser.

### Treasury Statistics and Charts

Every flow on the page is measured, never inferred from the balance:

- **Current balance** - the live treasury balance from dcrd (`gettreasurybalance`), with its USD value at today's rate.
- **Runway** - how many months the balance lasts spending the average of the last twelve full UTC months each month, while each month adds the block reward projected on dcrd's subsidy schedule (it shrinks by 100/101 every 6,144 blocks). Shown with the month it runs out and the next month's net flow.
- **Block reward, next 12 months** - dcrd's subsidy schedule (`CalcTreasurySubsidy`) over the coming months at the target block time. A projection.
- **Total spent** and **contributions** - from the stored records; spends include the fee the treasury paid for each.
- **Inflow vs outflow** - per year, or per month for one year: block reward and voluntary contributions stacked as inflow, spends as outflow, each counted in the UTC month of the block that carried it.
- **Balance history** - the treasury balance at the first block of every UTC month, cached on the backend.

### Active Treasury Votes

A live view of TSpends currently in the voting window (scanned from the mempool). For each active TSpend it shows:

- The **requested amount** in DCR and the **payee** (or transaction hash).
- **Blocks remaining** until the vote ends.
- The current **yes / no tally** and a yes/no split bar.
- Whether it is **passing** - a TSpend requires **60% yes** of the cast yes/no votes to pass (the 3/5 required-approval multiplier).

Expanding a card fetches that TSpend's full vote breakdown.

When nothing is in voting it reads **No treasury votes in progress.**

This panel shows the network-wide tally. To control how *your* wallet votes on these TSpends, use the **Treasury** tab in the wallet governance area.

### Treasury Spend Limit

dcrd's DCP-0013 expenditure rule, mirrored from dcrd's own code because no RPC exposes it: over a window of 6,912 blocks the treasury may spend the larger of 4% of its balance (plus what the window already spent) and a fixed floor, less what the window already spent. The card shows what that rule allows at the next treasury vote block, the window limit, the window's spends, and the balance counted. It is hidden when the agenda is not active.

### Treasury Refresh

dcrd keeps no index of treasury flows, so dcrpulse reads them from the chain and stores the results in your browser's local storage, in two halves that each reach their own height. The app ships a snapshot up to a recent block, so a refresh only reads the blocks after it.

- **Refresh** on the **Treasury Payments** card reads the treasury spends. dcrd accepts a treasury spend only in a treasury vote interval block (every 288th on mainnet), so it reads just those blocks and takes seconds.
- The refresh button on the **Inflow vs Outflow** chart first brings the payments up to date, then reads every block for the block reward per month and the contributions (TAdds). It runs in the background with its progress in the card and can take minutes. The chart counts spends only up to the block its flows reach.
- Each refresh starts one block above its own stored height, and runs only when you start it; one runs at a time.
- For every block read, dcrd's `gettreasurybalance` lists each treasury credit and debit. A block with nothing but its treasurybase adds to that month's block reward; any other block is fetched and its transactions classified with dcrd's own stake rules into contributions, spends and their fees, which must reproduce dcrd's list exactly.
- A refresh stops at the first block it cannot read, so each half always covers one unbroken range. The next refresh continues from there.
- Results are taken in once the refresh finishes, and only when they continue exactly where that half ends, so nothing is counted twice.
- **Export** writes the whole stored data set as JSON; **Import** takes each half of an export that reaches further than the stored one. The shipped snapshot loads the same way.

> Because the historical record lives in browser local storage, it is per-browser. A different browser starts from the shipped snapshot.

**API**:
- `GET /api/treasury/info` - current balance + active (mempool) TSpends
- `GET /api/treasury/balance-history` - balance at the first block of every UTC month
- `GET /api/treasury/spend-limit` - the DCP-0013 spend limit for a treasury vote block after the tip
- `GET /api/treasury/outlook` - projected block reward for the next twelve months
- `GET /api/treasury/runway` - months the balance lasts at a monthly spend, with the block reward on dcrd's schedule
- `POST /api/treasury/scan-history` - start a refresh: `{"kind":"payments"|"flows","paymentsFrom":N,"flowsFrom":N}` (rate-limited per kind)
- `GET /api/treasury/scan-progress` - progress of the running or last refresh
- `GET /api/treasury/scan-results` - what the last refresh recorded, one part per pass with the blocks it covers
- `GET /api/explorer/transactions/{txhash}` - the full vote breakdown for one TSpend, fetched when its card is expanded

---

## How Voting Is Gated and Cast

Each track casts votes differently, and dcrpulse follows the same model the daemons use.

**Consensus agendas**
- You set a **choice** per agenda; your tickets cast that choice automatically as they are selected to vote.
- Setting a choice requires the wallet passphrase. There is no separate "submit ballot" step - the choice itself is the instruction.

**Treasury spends (TSpends)**
- You set a **policy** (approve / reject / abstain) per treasury key and optionally per individual TSpend.
- Your wallet then votes on TSpends automatically according to those policies as it encounters them; there is no manual per-TSpend cast.
- Setting a policy requires the wallet passphrase.

**Politeia proposals**
- Voting is **on demand**: you open the vote modal, which computes eligibility (and fetches the ticket snapshot) only at that point.
- You then pick a choice and **sign and cast a ballot** with your eligible tickets in a single action, authorized by the wallet passphrase.
- Each ticket votes once per proposal; a second attempt is blocked and shown as already voted.

In all three cases the wallet is unlocked only for the moment of the change and the passphrase is never exposed to the frontend.

---

## Related Documentation

- **[Wallet Dashboard](wallet-dashboard.md)** - balances, accounts, and voting authority
- **[Staking Guide](staking-guide.md)** - buying tickets, which is what grants voting rights
- **[Wallet Setup](../guides/wallet-operations.md)** - initial wallet configuration

---

## Tips & Best Practices

### Consensus Voting
1. Check the **Consensus** tab when a deployment is active; agendas only appear during voting windows.
2. Set your choice early so your tickets vote it as they are called.
3. You can change a choice any time while the agenda is still open.

### Treasury Policies
1. Set a key-level policy as your standing default, then add per-TSpend overrides only where you want to deviate.
2. Remember the TSpend list only includes spends the wallet has actually seen; an empty list is normal.
3. Use the **Treasury** monitor page to watch live tallies, and the wallet **Treasury** tab to control your own vote.

### Politeia Proposals
1. Enable the Politeia toggle in **Privacy & Security** settings first.
2. Use the status filter (defaulting to **voting**) to find proposals you can still vote on.
3. Opening the vote modal does real work (it fetches a ticket snapshot), so open it when you intend to vote.
4. The **you voted: X** badge reflects your local record of past votes.
5. Export the archive now and then; importing it on another dashboard gives it the same verified proposals without asking Politeia.

---

## Troubleshooting

### Proposals Tab Shows "Politeia is disabled"
**Problem**: The proposals tab will not load any proposals.

**Solution**: Enable the Politeia external-request toggle in **Privacy & Security** settings. The proposal endpoints return 503 while it is off; the **finished** and **abandoned** filters still list the archived proposals.

### Verify Votes Stopped "on this node"
**Problem**: The vote check stops with an error naming a ticket "on this node".

**Solution**: The check reads each ticket from your own dcrd, which needs its transaction index (`--txindex`, on by default in the dcrpulse stack). Turn it back on if you removed it, and let dcrd finish building the index before checking again.

### No Consensus Agendas Listed
**Problem**: The Consensus tab is empty.

**Solution**: This is expected outside of an active voting deployment. Decred only lists agendas while a rule-change vote is scheduled.

### Refresh Button Is Disabled / Counting Down
**Problem**: You cannot refresh proposals immediately.

**Solution**: The list and detail views are cached with a refresh cooldown. Wait for the countdown (**Refresh in Xm**) to reach zero, or rely on the cached data, which is anchored to its last successful fetch.

### "None of your tickets are eligible"
**Problem**: The vote modal will not let you vote.

**Solutions**:
1. You must hold tickets that were live at the proposal's eligibility snapshot.
2. If you have already voted, the modal shows **You voted "X"** instead - each ticket votes once.
3. Watch-only wallets cannot vote, as voting requires signing with the wallet's keys.

### TSpend Overrides List Is Empty
**Problem**: The TSpend Overrides card shows no spends.

**Solution**: The wallet only tracks TSpends it has observed in the mempool or in mined blocks. With nothing currently active or recently seen, the list is empty. Use key-level policies for standing instructions.
