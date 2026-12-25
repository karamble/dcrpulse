// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"dcrpulse/internal/services"
	"dcrpulse/internal/utils"

	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Spend grants let a user authorize an identified agent to move funds WITHOUT
// ever giving the agent the wallet passphrase. The user enters the passphrase
// once in the dashboard; it is held here in memory only (never persisted, never
// sent to the agent) and used on the agent's behalf, bounded by account scope
// and amount caps. Grants are gone on restart by design.
//
// Authorization has two axes: a DCR spend budget (account scope + per-tx/daily
// caps + tripwire) for fund-moving tools, and a set of write scopes (see
// scopes.go) for non-fund write/action tools. The two combine: a fund move in a
// non-default channel (Lightning, dex.spend) requires both the scope and budget.

const grantWindow = 24 * time.Hour

// Denials an agent may see. They are deliberately actionable ("ask the user...")
// since the agent cannot self-serve a grant.
var (
	errNoGrant           = errors.New("no spend grant: ask the user to grant this agent spend access in the dashboard")
	errGrantExpired      = errors.New("spend grant has expired: ask the user to renew it")
	errAccountNotGranted = errors.New("this account is not covered by the agent's spend grant")
	errBadAmount         = errors.New("amount must be positive")
	errPerTxExceeded     = errors.New("amount exceeds the per-transaction cap of the spend grant")
	errAddrNotAllowed    = errors.New("recipient address is not on the spend grant's allowlist")
	errDailyExceeded     = errors.New("amount would exceed the spend grant's daily cap")
	errFeeHeadroom       = errors.New("the spend grant's daily cap has no room left for this payment's routing fee")
)

// scopeDenied is the denial returned when a grant exists but does not include
// the write scope a tool requires.
func scopeDenied(scope string) error {
	return fmt.Errorf("the agent's grant does not include the %q write scope: ask the user to enable it", scope)
}

// noScopeGrant is the no-grant denial for scope-gated tools. It names the
// missing write scope and avoids "spend" wording: most scoped actions (tor,
// timestamp, governance votes) move no funds, and errNoGrant's spend language
// reads wrong for them.
func noScopeGrant(scope string) error {
	return fmt.Errorf("no write grant: this tool needs the %q write scope: ask the user to grant it in the dashboard", scope)
}

// spendGrant is one agent's in-memory spend capability. Wallet sends and ticket
// purchases use the held passphrase within account scope and DCR caps. The
// writeScopes set enables other fund-moving/signing/write actions that have
// their own funding or auth: voting/staking sign with the held passphrase;
// Lightning spends from dcrlnd (counted against the daily cap); DEX trades via
// the unlocked DEX; Bison Relay writes move no funds.
type spendGrant struct {
	accounts    map[uint32]bool // wallet account numbers the agent may spend from
	perTxAtoms  int64           // literal per-transaction limit (0 permits nothing)
	dailyAtoms  int64           // literal daily limit (0 permits nothing)
	allowlist   map[string]bool // empty = any recipient allowed
	expiry      time.Time       // zero = never expires
	passphrase  []byte          // in memory only; zeroed on revoke/expiry
	writeScopes map[string]bool // granted write/action scopes (see scopes.go)

	spentAtoms  int64 // spent in the current rolling window (all DCR fund moves)
	windowStart time.Time

	// gen identifies this spend window. A reservation carries the gen it was
	// charged against so a refund cannot land on a different window.
	gen uint64

	// docGen bumps on every set() call (including edits that preserve the 24h
	// window), and walletGen captures services.WalletGeneration() at grant time.
	// Both are re-verified after operator approval so a concurrent grant edit,
	// revoke, or wallet switch cannot slip past gateApproval.
	docGen    uint64
	walletGen uint64
}

// hold is the receipt for a reservation, and the only way to refund one. It
// names the grant instance the amount was charged to, captured at reserve time:
// a tool holds a reservation across the whole spend, and the operator may
// revoke and re-issue while it runs, so reading the instance at refund time
// would read the wrong one.
type hold struct {
	store   *grantStore
	agentID string
	gen     uint64
}

// refund returns atoms to the grant the reservation was charged against. It is
// a no-op when that grant is gone or has been replaced.
func (h hold) refund(atoms int64) {
	if h.store == nil {
		return
	}
	h.store.refund(h.agentID, h.gen, atoms)
}

// GrantSpec is the user-provided definition of a spend grant.
type GrantSpec struct {
	Accounts    []uint32
	PerTxAtoms  int64
	DailyAtoms  int64
	Allowlist   []string
	Expiry      time.Time
	Passphrase  []byte
	WriteScopes []string
}

// GrantInfo is the dashboard-facing view of a grant. It never includes the
// passphrase. Amounts are atoms; the API layer converts to DCR for display.
type GrantInfo struct {
	Accounts    []uint32  `json:"accounts"`
	PerTxAtoms  int64     `json:"perTxAtoms"`
	DailyAtoms  int64     `json:"dailyAtoms"`
	Allowlist   []string  `json:"allowlist"`
	Expiry      time.Time `json:"expiry,omitempty"`
	SpentAtoms  int64     `json:"spentAtoms"`
	WindowStart time.Time `json:"windowStart"`
	WriteScopes []string  `json:"writeScopes"`
}

type grantStore struct {
	mu         sync.Mutex
	byAgent    map[string]*spendGrant
	nextGen    uint64 // monotonic; every spend window gets its own
	nextDocGen uint64 // monotonic; every set() call gets its own
}

func newGrantStore() *grantStore { return &grantStore{byAgent: map[string]*spendGrant{}} }

// set installs (or replaces) an agent's grant, copying the passphrase and
// zeroing any prior one.
func (s *grantStore) set(agentID string, spec GrantSpec, now time.Time) {
	s.mu.Lock()
	// Carry the current window across an edit. The daily allowance belongs to
	// the agent's spending, not to the grant document, so editing an unrelated
	// field must not hand back headroom already used. An explicit revoke drops
	// the grant and does start a fresh window.
	//
	// The generation follows the window, not the document: a reservation may be
	// refunded exactly while the spend it made is still counted. An edit that
	// carries the window keeps the generation, so a payment in flight is still
	// refundable; a fresh window gets a fresh generation, so a hold charged to
	// the old one cannot credit it.
	s.nextGen++
	s.nextDocGen++
	spent, windowStart, gen := int64(0), now, s.nextGen
	docGen := s.nextDocGen
	walletGen := services.WalletGeneration()
	if old := s.byAgent[agentID]; old != nil {
		utils.Zero(old.passphrase)
		if now.Sub(old.windowStart) < grantWindow {
			spent, windowStart, gen = old.spentAtoms, old.windowStart, old.gen
		}
	}
	accounts := make(map[uint32]bool, len(spec.Accounts))
	for _, a := range spec.Accounts {
		accounts[a] = true
	}
	allow := make(map[string]bool, len(spec.Allowlist))
	for _, a := range spec.Allowlist {
		if a != "" {
			allow[a] = true
		}
	}
	scopes := make(map[string]bool, len(spec.WriteScopes))
	for _, sc := range spec.WriteScopes {
		if sc != "" {
			scopes[sc] = true
		}
	}
	s.byAgent[agentID] = &spendGrant{
		gen:         gen,
		docGen:      docGen,
		walletGen:   walletGen,
		accounts:    accounts,
		perTxAtoms:  spec.PerTxAtoms,
		dailyAtoms:  spec.DailyAtoms,
		allowlist:   allow,
		expiry:      spec.Expiry,
		passphrase:  append([]byte(nil), spec.Passphrase...),
		writeScopes: scopes,
		spentAtoms:  spent,
		windowStart: windowStart,
	}
	s.mu.Unlock()
	// An approval already waiting was validated against the previous grant, so
	// make the agent ask again under the new one.
	approvals.cancelAgent(agentID)
}

// revoke removes an agent's grant, zeroes its passphrase, and fails any approval
// it is waiting on, so an operator's stop reaches work already in flight. Returns
// false if the agent had no grant. Every stop path reaches here: freezeAgent, the
// tripwire, the dashboard's revoke, and agent teardown.
func (s *grantStore) revoke(agentID string) bool {
	s.mu.Lock()
	g := s.byAgent[agentID]
	if g != nil {
		utils.Zero(g.passphrase)
		delete(s.byAgent, agentID)
	}
	s.mu.Unlock()
	// After the unlock: cancelAgent takes the approval registry's lock, and
	// holding both at once would order two locks for no reason.
	approvals.cancelAgent(agentID)
	return g != nil
}

// revokeAll clears every agent's grant, zeroing all held passphrases, and
// returns how many it removed. Used by the freeze-all kill-switch and by a
// change of the active wallet, since a grant names account numbers on the
// wallet it was issued against.
func (s *grantStore) revokeAll() int {
	s.mu.Lock()
	n := len(s.byAgent)
	for id, g := range s.byAgent {
		utils.Zero(g.passphrase)
		delete(s.byAgent, id)
	}
	s.mu.Unlock()
	// Every approval, not just those of agents that still held a grant: this is
	// the kill switch, and a waiting agent may already have lost its grant.
	approvals.cancelAll()
	return n
}

func (s *grantStore) info(agentID string) (GrantInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.byAgent[agentID]
	if g == nil {
		return GrantInfo{}, false
	}
	return GrantInfo{
		Accounts:    sortedUint32(g.accounts),
		PerTxAtoms:  g.perTxAtoms,
		DailyAtoms:  g.dailyAtoms,
		Allowlist:   sortedStrings(g.allowlist),
		Expiry:      g.expiry,
		SpentAtoms:  g.spentAtoms,
		WindowStart: g.windowStart,
		WriteScopes: sortedStrings(g.writeScopes),
	}, true
}

// currentLocked returns the agent's live grant, removing it (and zeroing the
// passphrase) if it has expired. The caller must hold s.mu.
func (s *grantStore) currentLocked(agentID string, now time.Time) (*spendGrant, error) {
	g := s.byAgent[agentID]
	if g == nil {
		return nil, errNoGrant
	}
	if !g.expiry.IsZero() && !now.Before(g.expiry) {
		utils.Zero(g.passphrase)
		delete(s.byAgent, agentID)
		return nil, errGrantExpired
	}
	return g, nil
}

// reserveLocked holds amountAtoms to the per-transaction cap and reserves it
// plus feeAtoms, dcrlnd's routing fee ceiling, against the daily cap. A daily
// shortfall only the fee causes is a plain denial. The caller must hold s.mu.
func (s *grantStore) reserveLocked(g *spendGrant, amountAtoms, feeAtoms int64, now time.Time) error {
	if amountAtoms <= 0 {
		return errBadAmount
	}
	// Caps are literal hard limits: a 0 cap permits nothing. There is no
	// "unlimited" - to allow spending, the user sets a positive cap.
	if amountAtoms > g.perTxAtoms {
		return errPerTxExceeded
	}
	if now.Sub(g.windowStart) >= grantWindow {
		// A new window is a new generation: it spends from zero, so a hold
		// charged to the window that just ended must not credit it.
		s.nextGen++
		g.spentAtoms, g.windowStart, g.gen = 0, now, s.nextGen
	}
	if g.spentAtoms+amountAtoms > g.dailyAtoms {
		return errDailyExceeded
	}
	if g.spentAtoms+amountAtoms+feeAtoms > g.dailyAtoms {
		return errFeeHeadroom
	}
	g.spentAtoms += amountAtoms + feeAtoms
	return nil
}

// verifyStillAuthorized checks that the exact grant document and wallet
// generation validated before gateApproval are still live and that the agent
// has not been blocked in the meantime.
func (s *grantStore) verifyStillAuthorized(agentID string, docGen, walletGen uint64, now time.Time) error {
	if a := reg.agent(agentID); a != nil && a.blocked.Load() {
		return errApprovalRevoked
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		return err
	}
	if g.docGen != docGen || services.WalletGeneration() != walletGen {
		return errApprovalRevoked
	}
	return nil
}

// authorize validates a proposed wallet send against the agent's grant, reserves
// the amount, and (when BR oversight is on) blocks for the operator's approval
// of action.
// On success it returns a private copy of the passphrase for immediate use and
// the hold to refund with if the spend subsequently fails.
func (s *grantStore) authorize(ctx context.Context, agentID string, account uint32, amountAtoms int64, toAddr, action string, now time.Time) ([]byte, hold, error) {
	pass, gen, docGen, walletGen, err := s.reserveForSend(agentID, account, amountAtoms, toAddr, now)
	if err != nil {
		return nil, hold{}, err
	}
	h, err := s.approveHold(ctx, agentID, gen, docGen, walletGen, amountAtoms, action)
	if err != nil {
		utils.Zero(pass)
		return nil, hold{}, err
	}
	return pass, h, nil
}

// approveHold returns the hold for a reservation once the operator approves action,
// refunding the reservation when the approval is refused or the grant changes
// before or during approval.
func (s *grantStore) approveHold(ctx context.Context, agentID string, gen, docGen, walletGen uint64, reserved int64, action string) (hold, error) {
	h := hold{store: s, agentID: agentID, gen: gen}
	recheck := func() error {
		return s.verifyStillAuthorized(agentID, docGen, walletGen, time.Now())
	}
	if err := gateApprovalChecked(ctx, agentID, action, recheck); err != nil {
		h.refund(reserved)
		return hold{}, err
	}
	return h, nil
}

// reserveForSend performs the locked grant validation and reservation for a
// wallet send, returning a private copy of the passphrase.
func (s *grantStore) reserveForSend(agentID string, account uint32, amountAtoms int64, toAddr string, now time.Time) ([]byte, uint64, uint64, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if !g.accounts[account] {
		return nil, 0, 0, 0, errAccountNotGranted
	}
	// The allowlist constrains address sends only; non-send spends (e.g. ticket
	// purchases) pass an empty address and are not allowlist-checked.
	if toAddr != "" && len(g.allowlist) > 0 && !g.allowlist[toAddr] {
		return nil, 0, 0, 0, errAddrNotAllowed
	}
	if err := s.reserveLocked(g, amountAtoms, 0, now); err != nil {
		return nil, 0, 0, 0, err
	}
	return append([]byte(nil), g.passphrase...), g.gen, g.docGen, g.walletGen, nil
}

// precheckAccount verifies a grant exists and covers the account, without
// reserving any amount. It lets account-spend tools reject early - before doing
// work like querying the chain for a ticket price - when there is no grant.
func (s *grantStore) precheckAccount(agentID string, account uint32, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		return err
	}
	if !g.accounts[account] {
		return errAccountNotGranted
	}
	return nil
}

// precheckGrant verifies a grant exists, without checking an account or scope.
// It lets a tool reject an ungranted agent before doing any work to resolve
// which account it would actually spend from.
func (s *grantStore) precheckGrant(agentID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.currentLocked(agentID, now)
	return err
}

// precheckScope verifies a grant exists and includes the scope, without
// reserving. It lets amount-derived spends (e.g. ln_pay) reject before doing
// work like decoding an invoice when access is not granted.
func (s *grantStore) precheckScope(agentID, scope string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		return err
	}
	if !g.writeScopes[scope] {
		return scopeDenied(scope)
	}
	return nil
}

// authorizeAction checks the grant includes the given write scope, for a
// non-fund, non-signing write (no amount, no passphrase).
func (s *grantStore) authorizeAction(agentID, scope string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		if errors.Is(err, errNoGrant) {
			return noScopeGrant(scope)
		}
		return err
	}
	if !g.writeScopes[scope] {
		return scopeDenied(scope)
	}
	return nil
}

// authorizeActionPass is authorizeAction for writes that sign with the held
// passphrase (governance voting, staking VSP-fee recovery). It returns a copy
// of the passphrase. Not amount-capped.
func (s *grantStore) authorizeActionPass(agentID, scope string, now time.Time) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		if errors.Is(err, errNoGrant) {
			return nil, noScopeGrant(scope)
		}
		return nil, err
	}
	if !g.writeScopes[scope] {
		return nil, scopeDenied(scope)
	}
	return append([]byte(nil), g.passphrase...), nil
}

// authorizeActionGated is authorizeAction plus the operator-approval gate, for
// writes that arm an autonomous spender (DEX bond auto-renewal, Lightning
// autopilot). No amount is reserved because none is known at call time, so the
// approval is the last human checkpoint before the armed component starts
// moving funds on its own.
func (s *grantStore) authorizeActionGated(ctx context.Context, agentID, scope, action string, now time.Time) error {
	s.mu.Lock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		s.mu.Unlock()
		if errors.Is(err, errNoGrant) {
			return noScopeGrant(scope)
		}
		return err
	}
	if !g.writeScopes[scope] {
		s.mu.Unlock()
		return scopeDenied(scope)
	}
	docGen, walletGen := g.docGen, g.walletGen
	s.mu.Unlock()
	recheck := func() error {
		return s.verifyStillAuthorized(agentID, docGen, walletGen, time.Now())
	}
	return gateApprovalChecked(ctx, agentID, action, recheck)
}

// authorizeLightning checks the lightning scope, reserves amountAtoms plus its
// routing fee ceiling feeAtoms against the caps, and (when BR oversight is on)
// blocks for the operator's approval of action. No passphrase is returned: dcrlnd is
// unlocked separately. It returns the hold to refund with if the payment then
// fails.
func (s *grantStore) authorizeLightning(ctx context.Context, agentID string, amountAtoms, feeAtoms int64, action string, now time.Time) (hold, error) {
	gen, docGen, walletGen, err := s.reserveLightning(agentID, amountAtoms, feeAtoms, now)
	if err != nil {
		return hold{}, err
	}
	return s.approveHold(ctx, agentID, gen, docGen, walletGen, amountAtoms+feeAtoms, action)
}

func (s *grantStore) reserveLightning(agentID string, amountAtoms, feeAtoms int64, now time.Time) (uint64, uint64, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		return 0, 0, 0, err
	}
	if !g.writeScopes[scopeLightning] {
		return 0, 0, 0, scopeDenied(scopeLightning)
	}
	if err := s.reserveLocked(g, amountAtoms, feeAtoms, now); err != nil {
		return 0, 0, 0, err
	}
	return g.gen, g.docGen, g.walletGen, nil
}

// authorizeVSPRun checks the staking scope and both accounts a VSP maintenance
// run moves fees between, and returns a copy of the passphrase. VSP fees are an
// operating cost, not a transfer, so nothing is reserved against the caps.
func (s *grantStore) authorizeVSPRun(agentID string, account, changeAccount uint32, now time.Time) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		if errors.Is(err, errNoGrant) {
			return nil, noScopeGrant(scopeStaking)
		}
		return nil, err
	}
	if !g.writeScopes[scopeStaking] {
		return nil, scopeDenied(scopeStaking)
	}
	if !g.accounts[account] || !g.accounts[changeAccount] {
		return nil, errAccountNotGranted
	}
	return append([]byte(nil), g.passphrase...), nil
}

// authorizeSpendScoped checks the given fund scope and, when amountAtoms>0
// (DCR-denominated), reserves it plus feeAtoms against the caps. Non-DCR moves
// (other DEX assets) pass 0 and are scope-gated only - the DCR cap cannot bound
// a non-DCR amount. No wallet passphrase (the DEX and dcrlnd are unlocked
// separately). The action describes the spend in the operator's approval
// message, so it comes from the caller rather than being fixed here: the same
// reservation serves DEX moves and paid Bison Relay downloads. It returns the
// hold to refund with if a reserved spend then fails; a scope-only call reserves
// nothing, and refunding its hold is a no-op.
func (s *grantStore) authorizeSpendScoped(ctx context.Context, agentID, scope string, amountAtoms, feeAtoms int64, action string, now time.Time) (hold, error) {
	gen, docGen, walletGen, err := s.reserveSpendScoped(agentID, scope, amountAtoms, feeAtoms, now)
	if err != nil {
		return hold{}, err
	}
	return s.approveHold(ctx, agentID, gen, docGen, walletGen, amountAtoms+feeAtoms, action)
}

func (s *grantStore) reserveSpendScoped(agentID, scope string, amountAtoms, feeAtoms int64, now time.Time) (uint64, uint64, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, err := s.currentLocked(agentID, now)
	if err != nil {
		if errors.Is(err, errNoGrant) {
			return 0, 0, 0, noScopeGrant(scope)
		}
		return 0, 0, 0, err
	}
	if !g.writeScopes[scope] {
		return 0, 0, 0, scopeDenied(scope)
	}
	// Only a zero amount means "not DCR-denominated". A negative one is a
	// caller bug (an unsigned amount that overflowed int64) and must not slip
	// past the caps the way a zero legitimately does.
	if amountAtoms < 0 {
		return 0, 0, 0, errBadAmount
	}
	if amountAtoms > 0 {
		if err := s.reserveLocked(g, amountAtoms, feeAtoms, now); err != nil {
			return 0, 0, 0, err
		}
	}
	return g.gen, g.docGen, g.walletGen, nil
}

// refund returns reserved spend headroom after a failed transaction. Only a
// positive amount is meaningful: refunding zero is a no-op and refunding a
// negative would add to the spent total and, via the clamp below, hand back the
// whole window's headroom.
func (s *grantStore) refund(agentID string, gen uint64, amountAtoms int64) {
	if amountAtoms <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.byAgent[agentID]
	if g == nil {
		return
	}
	if g.gen != gen {
		// The window this was charged to is gone. Drop the credit: the
		// alternative is handing the current grant headroom it never spent,
		// at the moment the operator was tightening it. Under-crediting an
		// agent is recoverable; over-crediting one is not.
		mcpLog.Warnf("Agent %s: dropped a %d atom refund charged to a replaced grant", agentID, amountAtoms)
		return
	}
	g.spentAtoms -= amountAtoms
	if g.spentAtoms < 0 {
		g.spentAtoms = 0
	}
}

func sortedUint32(m map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func sortedStrings(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// grants is the process-wide in-memory grant store.
var grants = newGrantStore()

// ErrAgentNotFound is returned when setting a grant for a revoked/missing agent.
var ErrAgentNotFound = errors.New("agent not found")

// ErrAgentBlocked is returned when setting a grant for a frozen/blocked agent.
var ErrAgentBlocked = errors.New("agent is blocked; unblock it before granting spend access")

// SetSpendGrantActive installs a spend grant only if the agent still exists and
// is not blocked, serialized against RevokeAgent and FreezeAllAgents under
// reg.mu so a grant cannot be orphaned across passphrase verification.
func SetSpendGrantActive(agentID string, spec GrantSpec) error {
	reg.mu.Lock()
	a := reg.agents[agentID]
	if a == nil {
		reg.mu.Unlock()
		return ErrAgentNotFound
	}
	if a.blocked.Load() {
		reg.mu.Unlock()
		return ErrAgentBlocked
	}
	grants.set(agentID, spec, time.Now())
	reg.mu.Unlock()
	invalidateAgentServer(agentID)
	return nil
}

// SetSpendGrant installs (or replaces) the spend grant for an agent. The
// passphrase is copied into memory and never persisted.
// SetSpendGrant records a grant and rebuilds the agent's scoped server, because
// the tool descriptions name the accounts the grant covers; without this the
// agent keeps reading the grant state from whenever its server was first built.
func SetSpendGrant(agentID string, spec GrantSpec) {
	grants.set(agentID, spec, time.Now())
	invalidateAgentServer(agentID)
}

// RevokeSpendGrant clears an agent's spend grant, zeroing the passphrase.
func RevokeSpendGrant(agentID string) bool {
	revoked := grants.revoke(agentID)
	if revoked {
		invalidateAgentServer(agentID)
	}
	return revoked
}

// SpendGrantInfo returns the (passphrase-free) grant view for the dashboard.
func SpendGrantInfo(agentID string) (GrantInfo, bool) { return grants.info(agentID) }
