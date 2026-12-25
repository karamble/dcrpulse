// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/decred/dcrd/dcrutil/v4"

	"dcrpulse/internal/config"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
)

// Bison Relay oversight loop. When the user enables it and selects a contact,
// every fund-moving agent action must be approved by the user over a BR DM
// before it executes, and successful fund moves (and tripwire blocks) are
// reported to that contact. The contact is a hex peer UID the dashboard has
// already completed key exchange with. Disabled by default; spend caps and the
// tripwire are unchanged and apply on top of (never replaced by) approval.

const approvalTimeout = 2 * time.Minute

// maxPendingPerAgent bounds how many approvals one agent can hold open. One is
// the normal case and calls are served concurrently, so a few is plausible;
// beyond that an agent is either malfunctioning or flooding the operator, who
// pays a DM for each.
const maxPendingPerAgent = 3

var (
	// These denials are NOT spend-limit violations, so isOverLimit reports false
	// and the tripwire does not fire: a refused approval is an operator choice,
	// not a compromised agent.
	errApprovalDenied      = errors.New("the operator denied this spend over Bison Relay")
	errApprovalFrozen      = errors.New("the operator denied this spend and blocked this agent over Bison Relay")
	errApprovalTimeout     = errors.New("operator approval timed out over Bison Relay; the spend was not made")
	errApprovalUnreachable = errors.New("could not reach the operator over Bison Relay for approval; the spend was refused")
	errApprovalRevoked     = errors.New("the agent's authority was withdrawn while this spend awaited approval")
	errApprovalPending     = errors.New("this agent already has the most approvals it may keep waiting on the operator")
)

// approvalVerdict is the operator's reply to a fund-move approval request.
// freeze means deny AND block the agent (revoke its grant and block its token,
// the same effect as the tripwire) for an emergency stop over Bison Relay.
type approvalVerdict struct {
	approved bool
	freeze   bool
	// cancelled marks an approval failed because the agent lost its authority
	// while waiting, rather than by any reply from the operator.
	cancelled bool
}

// cfgPath locates the global config; tests point it at a temp file. Mirrors
// internal/auth, which needed the same seam for the same reason.
var cfgPath = config.GlobalCfgPath

// oversightState caches the last oversight settings read successfully. The
// settings are read on every gated call, every audit row and every inbound PM,
// so this is both what keeps an unreadable config from reopening the gate and
// what keeps it from becoming a hot failing read.
//
// known is false only until the first successful read. An absent config counts
// as a success and means "not configured", which readRawJSON already reports
// separately from a file it cannot use.
var oversightState struct {
	mu          sync.RWMutex
	enabled     bool
	contact     string
	known       bool
	degraded    bool // the last read failed; serving the cached values
	cachedPath  string
	cachedMtime time.Time
	cachedSize  int64
	cachedExist bool
}

// oversightConfig reports whether the BR oversight loop is enabled, the hex UID
// of the contact that receives approval requests and spend notifications, and
// whether the settings are known at all.
//
// A config that exists but cannot be read or parsed does NOT mean "off": it
// means unknown, and the caller must not silently drop the operator's
// checkpoint. Mirrors auth.Init, which locks the gate on the same distinction
// rather than leaving it open. A wrong-typed key is treated the same way, since
// it is corruption of the same document.
func oversightConfig() (enabled bool, contact string, known bool) {
	path := cfgPath()
	fi, statErr := os.Stat(path)
	if statErr == nil {
		oversightState.mu.RLock()
		hit := oversightState.known && !oversightState.degraded &&
			oversightState.cachedExist && oversightState.cachedPath == path &&
			oversightState.cachedSize == fi.Size() &&
			oversightState.cachedMtime.Equal(fi.ModTime()) &&
			time.Since(fi.ModTime()) >= time.Second
		if hit {
			e, c, k := oversightState.enabled, oversightState.contact, oversightState.known
			oversightState.mu.RUnlock()
			return e, c, k
		}
		oversightState.mu.RUnlock()
	}

	gc, err := config.LoadGlobalCfgAt(path)
	if err == nil {
		if _, e := gc.Get(config.KeyMCPNotifyEnabled, &enabled); e != nil {
			err = e
		}
	}
	if err == nil {
		if _, e := gc.Get(config.KeyMCPNotifyContact, &contact); e != nil {
			err = e
		}
	}
	if err != nil {
		return oversightDegraded(err)
	}

	contact = strings.TrimSpace(contact)
	oversightState.mu.Lock()
	defer oversightState.mu.Unlock()
	if oversightState.degraded {
		mcpLog.Warnf("Oversight settings readable again; the approval gate is back on the persisted state")
	}
	oversightState.enabled, oversightState.contact = enabled, contact
	oversightState.known, oversightState.degraded = true, false
	oversightState.cachedPath = path
	if statErr == nil {
		oversightState.cachedExist = true
		oversightState.cachedMtime = fi.ModTime()
		oversightState.cachedSize = fi.Size()
	} else {
		oversightState.cachedExist = false
	}
	return enabled, contact, true
}

// oversightDegraded serves the cached settings after a failed read, logging only
// on the transition so a config error cannot emit a line per spend attempt.
func oversightDegraded(err error) (bool, string, bool) {
	oversightState.mu.Lock()
	defer oversightState.mu.Unlock()
	if !oversightState.degraded {
		oversightState.degraded = true
		if oversightState.known {
			mcpLog.Errorf("Oversight settings could not be read, using the last known state: %v", err)
		} else {
			mcpLog.Errorf("Oversight settings could not be read and have never been read; fund moves will be refused: %v", err)
		}
	}
	return oversightState.enabled, oversightState.contact, oversightState.known
}

// oversightDegradedNow reports whether the settings are being served from cache.
func oversightDegradedNow() bool {
	oversightState.mu.RLock()
	defer oversightState.mu.RUnlock()
	return oversightState.degraded
}

// oversightSettings reads the oversight configuration. A variable so a test can
// drive the paths that only run while oversight is on, which otherwise cannot be
// reached without the dashboard's config mount.
var oversightSettings = oversightConfig

// sendApprovalPM delivers an approval request to the operator. A variable for
// the same reason: without it no oversight-gated path can be exercised at all,
// because every one of them stops at this message.
var sendApprovalPM = rpc.BrclientdSendPM

// SetOversightConfig persists the BR oversight on/off state and target contact.
func SetOversightConfig(enabled bool, contact string) error {
	gc, err := config.LoadGlobalCfgAt(cfgPath())
	if err != nil {
		return err
	}
	if err := gc.Set(config.KeyMCPNotifyEnabled, enabled); err != nil {
		return err
	}
	if err := gc.Set(config.KeyMCPNotifyContact, strings.TrimSpace(contact)); err != nil {
		return err
	}
	if err := gc.Save(); err != nil {
		return err
	}
	// Refresh the cache: reads are served from it now, so without this the
	// operator's toggle would not take effect until the next restart.
	oversightState.mu.Lock()
	oversightState.enabled, oversightState.contact = enabled, strings.TrimSpace(contact)
	oversightState.known, oversightState.degraded = true, false
	oversightState.mu.Unlock()
	return nil
}

// OversightConfig is the dashboard-facing view of the oversight settings.
type OversightConfig struct {
	Enabled bool   `json:"enabled"`
	Contact string `json:"contact"`
	// Degraded reports that config.json could not be read and these are the
	// last known values, so the Settings page can say the state is unknown
	// rather than reporting a confident "off".
	Degraded bool `json:"degraded"`
}

// Oversight returns the current oversight settings for the Settings UI.
func Oversight() OversightConfig {
	enabled, contact, _ := oversightSettings()
	return OversightConfig{Enabled: enabled, Contact: contact, Degraded: oversightDegradedNow()}
}

// newApprovalID generates an approval id. A variable so a test can force the
// collision the short id makes possible but random generation almost never hits.
var newApprovalID = func() (string, error) { return randomHex(2) } // short, so the operator can type it back

// pendingApproval is one approval awaiting a reply, and the agent it is for.
type pendingApproval struct {
	ch    chan approvalVerdict
	agent string
}

// retiredApproval is an id that has left the pending set, kept for one
// approvalTimeout. It lets a reply arriving after its request gave up still name
// the agent, and keeps the id from being reissued while that can happen.
type retiredApproval struct {
	agent string
	at    time.Time
	// abandoned marks a request that ended with no reply, so it still counts
	// against the agent's cap: the operator was DMed and never got to answer.
	abandoned bool
}

// approvalRegistry tracks fund-move approvals awaiting an operator reply.
type approvalRegistry struct {
	mu      sync.Mutex
	pending map[string]pendingApproval
	retired map[string]retiredApproval
	now     func() time.Time
}

func newApprovalRegistry() *approvalRegistry {
	return &approvalRegistry{
		pending: map[string]pendingApproval{},
		retired: map[string]retiredApproval{},
		now:     time.Now,
	}
}

// pruneLocked forgets ids retired longer ago than a reply could still arrive.
func (r *approvalRegistry) pruneLocked() {
	for id, t := range r.retired {
		if r.now().Sub(t.at) >= approvalTimeout {
			delete(r.retired, id)
		}
	}
}

// retireLocked moves an entry out of the pending set, keeping its id reserved.
func (r *approvalRegistry) retireLocked(id string, p pendingApproval, abandoned bool) {
	delete(r.pending, id)
	r.retired[id] = retiredApproval{agent: p.agent, at: r.now(), abandoned: abandoned}
}

// agentFor names the agent an id belongs to, waiting or recently retired. The
// caller must not hold the lock when acting on the result: freezing takes others.
func (r *approvalRegistry) agentFor(id string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.pending[id]; ok {
		return p.agent, true
	}
	if t, ok := r.retired[id]; ok {
		return t.agent, true
	}
	return "", false
}

// register reserves a fresh id for this agent. It never replaces a live entry:
// an id that silently changed hands would route the operator's reply to a
// request they were never shown.
func (r *approvalRegistry) register(agentID string) (string, chan approvalVerdict, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	held := 0
	for _, p := range r.pending {
		if p.agent == agentID {
			held++
		}
	}
	for _, t := range r.retired {
		if t.agent == agentID && t.abandoned {
			held++
		}
	}
	if held >= maxPendingPerAgent {
		return "", nil, errApprovalPending
	}
	for i := 0; i < 8; i++ {
		id, err := newApprovalID()
		if err != nil {
			return "", nil, errApprovalUnreachable
		}
		if _, taken := r.pending[id]; taken {
			continue
		}
		if _, reserved := r.retired[id]; reserved {
			continue
		}
		ch := make(chan approvalVerdict, 1)
		r.pending[id] = pendingApproval{ch: ch, agent: agentID}
		return id, ch, nil
	}
	return "", nil, errApprovalUnreachable
}

// cancelAll fails every approval in flight, for the freeze-all kill switch: it
// must reach a waiting approval whether or not that agent still holds a grant.
func (r *approvalRegistry) cancelAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.pending {
		r.retireLocked(id, p, false)
		p.ch <- approvalVerdict{cancelled: true}
	}
}

// cancelAgent fails every approval this agent is waiting on. Deleting before the
// send is what keeps it safe: resolve does the same, so a verdict and a cancel
// can never both write to one buffered channel.
func (r *approvalRegistry) cancelAgent(agentID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.pending {
		if p.agent != agentID {
			continue
		}
		r.retireLocked(id, p, false)
		p.ch <- approvalVerdict{cancelled: true}
	}
}

// clear retires a request that ended with no reply. A no-op once the entry has
// left, so the deferred call after a resolve does not overwrite its record.
func (r *approvalRegistry) clear(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.pending[id]; ok {
		r.retireLocked(id, p, true)
	}
}

// resolve delivers a verdict to the pending approval with this id. Returns true
// if a matching request was waiting.
func (r *approvalRegistry) resolve(id string, v approvalVerdict) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pending[id]
	if !ok {
		return false
	}
	r.retireLocked(id, p, false)
	p.ch <- v
	return true
}

var approvals = newApprovalRegistry()

// gateApproval blocks for the operator's approval over Bison Relay before a fund
// move. It is a no-op (proceed) when oversight is disabled or no contact is set.
// When enabled it DMs the contact and waits for an approve/deny reply, the
// timeout, or the agent's request being cancelled; it fails closed (refuse) if
// the operator cannot be reached. The caller must hold no locks: this blocks.
func gateApproval(ctx context.Context, agentID, action string) error {
	return gateApprovalChecked(ctx, agentID, action, nil)
}

func gateApprovalChecked(ctx context.Context, agentID, action string, recheck func() error) error {
	enabled, contact, known := oversightSettings()
	// Ordered like RequireAuth, which tests Locked() before Enabled(): settings
	// we have never read cannot be reported as "oversight off".
	if !known {
		return errApprovalUnreachable
	}
	if !enabled || contact == "" {
		if recheck != nil {
			return recheck()
		}
		return nil
	}
	id, ch, err := approvals.register(agentID)
	if err != nil {
		return err
	}
	defer approvals.clear(id)

	// Re-verify after registration so a grant edit, revoke, freeze, or wallet
	// switch that ran before approvals.register cannot slip past cancelAgent.
	if recheck != nil {
		if err := recheck(); err != nil {
			return err
		}
	}

	name := reg.name(agentID)
	if name == "" {
		name = agentID
	}
	mins := int(approvalTimeout / time.Minute)
	// The action carries agent- and payee-supplied strings; escaped, they can
	// neither break the line nor reorder what the operator reads.
	msg := fmt.Sprintf(approvalPromptPrefix+"%s]: agent %q wants to %s. Reply \"yes %s\" to approve, \"no %s\" to deny, or \"no %s freeze\" to deny and block this agent. Expires in %d min.",
		id, name, sanitizeLogField(action), id, id, id, mins)

	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	sendErr := sendApprovalPM(sctx, contact, msg)
	cancel()
	if sendErr != nil {
		return errApprovalUnreachable
	}

	select {
	case v := <-ch:
		if v.cancelled {
			return errApprovalRevoked
		}
		if v.freeze {
			// The freeze itself is applied by the reply consumer, so it lands
			// even when no request is still waiting to hear it.
			return errApprovalFrozen
		}
		if !v.approved {
			return errApprovalDenied
		}
		// Confirm the exact grant document, wallet generation, and non-blocked
		// state still hold after operator approval.
		if recheck != nil {
			if err := recheck(); err != nil {
				return err
			}
		} else if err := grants.precheckGrant(agentID, time.Now()); err != nil {
			return err
		}
		return nil
	case <-time.After(approvalTimeout):
		return errApprovalTimeout
	case <-ctx.Done():
		return ctx.Err()
	}
}

// startOversightConsumer watches incoming Bison Relay PMs for approve/deny
// replies from the configured contact and resolves pending approvals. Runs for
// the process lifetime; started once alongside the resource feeds.
func startOversightConsumer() {
	ch, _ := services.Bisonrelay().Subscribe(64)
	for evt := range ch {
		if evt.Type != "pm" {
			continue
		}
		var p struct {
			From    string `json:"from"`
			Message string `json:"message"`
		}
		if json.Unmarshal(evt.Payload, &p) != nil {
			continue
		}
		_, contact, _ := oversightSettings()
		if contact == "" || !strings.EqualFold(strings.TrimSpace(p.From), contact) {
			continue
		}
		handleApprovalReply(p.Message)
	}
}

// handleApprovalReply parses an operator reply and resolves the pending approval
// whose id the reply carries. The id is REQUIRED: "yes <id>" / "no <id>" (also
// approve/deny/ok/y/n, case-insensitive). A bare verdict with no id is ignored,
// so a stale or late reply can never resolve a request it does not name. The
// word "freeze" (or "block") anywhere in the reply denies the spend AND blocks
// the agent, for an emergency stop.
func handleApprovalReply(text string) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(text)))
	if len(fields) < 2 {
		return
	}
	verdict, ok := parseVerdict(fields[0])
	if !ok {
		return
	}
	freeze := false
	for _, f := range fields[1:] {
		if f == "freeze" || f == "block" {
			freeze = true
			verdict = false // freezing always denies the spend
		}
	}
	for _, f := range fields[1:] {
		if f == "" || f == "freeze" || f == "block" {
			continue
		}
		resolved := approvals.resolve(f, approvalVerdict{approved: verdict, freeze: freeze})
		if freeze {
			// Applied here rather than by the waiting request: a freeze that
			// arrives after the request gave up, or that loses the race with its
			// own timeout, must still block the agent it names.
			if agentID, ok := approvals.agentFor(f); ok {
				freezeAgent(agentID)
				return
			}
		}
		if resolved {
			return
		}
	}
}

func parseVerdict(s string) (verdict bool, ok bool) {
	switch s {
	case "yes", "y", "approve", "approved", "ok", "accept":
		return true, true
	case "no", "n", "deny", "denied", "reject", "cancel":
		return false, true
	}
	return false, false
}

// freezeAgent denies-and-blocks an agent: it revokes the agent's spend grant and
// blocks its token (the same effect as the tripwire), so the agent cannot spend
// or reconnect until the user unblocks it in the dashboard. Triggered when an
// approval reply includes "freeze".
func freezeAgent(agentID string) {
	blockAndPersist(agentID)
	// Unlike the tripwire, which records at each tool call site, this path has
	// none - so without this the operator's own freeze leaves no trace in the
	// trail they would go to afterwards.
	if a := reg.agent(agentID); a != nil {
		recordSpend(a, "oversight_freeze", 0, 0, "", "blocked",
			"the operator replied freeze: grant revoked and token blocked")
	}
}

// spendNotice is the operator message for an audit row, or "" for a row the
// operator is not told about - a denial, an error, or a call that changed
// nothing.
func spendNotice(e AuditEntry) string {
	switch {
	case e.Result == "ok" && e.AmountDCR > 0:
		return fmt.Sprintf("dcrpulse: agent %q sent %.8f DCR via %s%s. %s",
			e.Agent, e.AmountDCR, e.Tool, targetSuffix(e.Target), detailSuffix(e.Detail))
	case e.Result == "blocked":
		return fmt.Sprintf("dcrpulse ALERT: agent %q was BLOCKED attempting %s (%.8f DCR%s): %s",
			e.Agent, e.Tool, e.AmountDCR, targetSuffix(e.Target), e.Detail)
	}
	return ""
}

// spendNotices counts the notices still being sent, which Stop waits for.
var spendNotices sync.WaitGroup

// notifySpend reports a spend outcome to the configured contact when oversight is
// on. Only fund movements (result "ok" with a positive amount) and tripwire
// blocks are reported; routine denials are not, since the operator already saw
// the approval request. Sent in the background so it never blocks the spend path.
func notifySpend(e AuditEntry) {
	enabled, contact, _ := oversightSettings()
	if !enabled || contact == "" {
		return
	}
	msg := spendNotice(e)
	if msg == "" {
		return
	}
	spendNotices.Add(1)
	go func(to, body string) {
		defer spendNotices.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = rpc.BrclientdSendPM(sctx, to, body)
	}(contact, msg)
}

func targetSuffix(t string) string {
	if t == "" {
		return ""
	}
	return " to " + t
}

func detailSuffix(d string) string {
	if d == "" {
		return ""
	}
	return "txid " + d
}

// dcrAmountStr formats atoms as a DCR string for approval and notification DMs.
func dcrAmountStr(atoms int64) string {
	return fmt.Sprintf("%.8f DCR", dcrutil.Amount(atoms).ToCoin())
}

// errOversightContact refuses an agent's attempt to reach the operator's
// oversight contact.
var errOversightContact = errors.New("this contact receives dcrpulse's own approval requests and cannot be addressed by an agent")

var (
	errNoSuchRecipient    = errors.New("no contact has that uid, nick or alias")
	errAmbiguousRecipient = errors.New("more than one contact has that nick; name the contact by uid")

	// recipientContacts is the contact list agentRecipient resolves names
	// against; a variable so tests can stand in for brclientd.
	recipientContacts = brContactEntries
)

// agentRecipient resolves the contact an agent names to a single uid: a 64-hex
// uid as given, otherwise the one contact whose nick or alias equals the name
// exactly. The oversight contact is refused by that uid, so whatever name the
// agent used, the check and the send concern the same contact. A contact lookup
// that fails refuses rather than guessing.
func agentRecipient(ctx context.Context, target string) (string, error) {
	uid, toApprover, err := agentPMRecipient(ctx, target)
	if err != nil {
		return "", err
	}
	if toApprover {
		return "", errOversightContact
	}
	return uid, nil
}

// agentPMRecipient resolves a recipient like agentRecipient but reports the
// oversight contact instead of refusing it: private messages may reach it,
// labelled by labelForApprover.
func agentPMRecipient(ctx context.Context, target string) (string, bool, error) {
	target = strings.TrimSpace(target)
	uid := strings.ToLower(target)
	if !brUIDRe.MatchString(target) {
		entries, err := recipientContacts(ctx)
		if err != nil {
			return "", false, fmt.Errorf("resolve the recipient: %w", err)
		}
		if uid, err = matchRecipient(target, entries); err != nil {
			return "", false, err
		}
	}
	return uid, isApprover(uid), nil
}

// isApprover reports whether uid is the configured oversight contact.
func isApprover(uid string) bool {
	enabled, contact, _ := oversightSettings()
	return enabled && contact != "" && strings.EqualFold(strings.TrimSpace(uid), strings.TrimSpace(contact))
}

// approvalPromptPrefix starts every approval request dcrpulse sends.
const approvalPromptPrefix = "dcrpulse approval ["

// errApprovalLookalike refuses agent text for the oversight contact that could
// be read as an approval request.
var errApprovalLookalike = errors.New("a message to the oversight contact cannot contain \"dcrpulse approval\"")

// approvalIDRE matches the shape of an approval id (newApprovalID).
var approvalIDRE = regexp.MustCompile(`^[0-9a-f]{4}$`)

// labelForApprover marks an agent's message to the oversight contact with the
// agent's name, so it cannot pass for dcrpulse's own approval requests.
func labelForApprover(agentName, text string) (string, error) {
	if strings.Contains(strings.ToLower(text), "dcrpulse approval") {
		return "", errApprovalLookalike
	}
	return fmt.Sprintf("[agent %q] %s", agentName, text), nil
}

// isApprovalTraffic reports whether a message in the oversight thread is an
// approval request or a verdict naming an approval id.
func isApprovalTraffic(text string) bool {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, approvalPromptPrefix) {
		return true
	}
	fields := strings.Fields(strings.ToLower(text))
	if len(fields) < 2 {
		return false
	}
	if _, ok := parseVerdict(fields[0]); !ok {
		return false
	}
	for _, f := range fields[1:] {
		if approvalIDRE.MatchString(f) {
			return true
		}
	}
	return false
}

// withoutApprovalTraffic drops approval requests and verdicts from history
// entries of the oversight thread.
func withoutApprovalTraffic(entries []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if msg, _ := e["message"].(string); isApprovalTraffic(msg) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// matchRecipient finds the one contact whose nick or alias is exactly name.
// Uid prefixes and lookalike names are not accepted: brclientd resolves the
// same way, and a looser match here would let the check and the send disagree.
func matchRecipient(name string, entries []map[string]any) (string, error) {
	var found string
	for _, entry := range entries {
		uid, nick, alias, _ := brContactStrings(entry)
		if !brUIDRe.MatchString(uid) || name == "" || (name != nick && name != alias) {
			continue
		}
		if found != "" && !strings.EqualFold(found, uid) {
			return "", errAmbiguousRecipient
		}
		found = strings.ToLower(uid)
	}
	if found == "" {
		return "", errNoSuchRecipient
	}
	return found, nil
}
