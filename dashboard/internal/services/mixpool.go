// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"dcrpulse/internal/rpc"

	"github.com/decred/dcrd/dcrjson/v4"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/mixing"
)

// Reasons a mixpool snapshot is unavailable.
const (
	MixpoolLoading     = "loading"
	MixpoolUnsupported = "unsupported"
	MixpoolUnreachable = "unreachable"
	// MixpoolErrored: dcrd answered but getmixpoolinfo failed; Error says why.
	MixpoolErrored = "error"
	// MixpoolSPV: the box runs in SPV mode, so there is no node to ask.
	MixpoolSPV = "spv"
)

const (
	mixpoolPoll            = 15 * time.Second
	mixpoolPollUnreachable = time.Minute
	mixpoolPollUnsupported = 10 * time.Minute
	// One day of ten-minute rounds.
	mixpoolMaxRounds = 144
	// Our requests still unresolved this many rounds later are dropped.
	mixpoolPendingRounds = 6
)

// getmixpoolinfo result shapes (dcrd 2.2).
type rawMixpoolInfo struct {
	Epoch     int64           `json:"epoch"`
	NextEpoch int64           `json:"nextepoch"`
	Pairings  []rawMixPairing `json:"pairings"`
}

type rawMixPairing struct {
	MixAmount    float64         `json:"mixamount"`
	ScriptClass  string          `json:"scriptclass"`
	TxVersion    uint16          `json:"txversion"`
	LockTime     uint32          `json:"locktime"`
	PairingFlags uint8           `json:"pairingflags"`
	PairRequests []rawMixPairReq `json:"pairrequests"`
}

type rawMixPairReq struct {
	Hash         string       `json:"hash"`
	Identity     string       `json:"identity"`
	MessageCount uint32       `json:"messagecount"`
	InputValue   float64      `json:"inputvalue"`
	UTXOs        []rawMixUTXO `json:"utxos"`
	Expiry       uint32       `json:"expiry"`
}

type rawMixUTXO struct {
	Txid string `json:"txid"`
	Vout uint32 `json:"vout"`
	Tree int8   `json:"tree"`
}

// MixpoolTally counts pair requests, the mixed outputs they ask for and the
// DCR they bring.
type MixpoolTally struct {
	Requests int     `json:"requests"`
	Outputs  int     `json:"outputs"`
	Input    float64 `json:"input"`
}

type tally struct {
	requests, outputs int
	input             dcrutil.Amount
}

func (t *tally) add(outputs uint32, input dcrutil.Amount) {
	t.requests++
	t.outputs += int(outputs)
	t.input += input
}

func (t tally) view() MixpoolTally {
	return MixpoolTally{Requests: t.requests, Outputs: t.outputs, Input: t.input.ToCoin()}
}

// MixpoolGroup is one set of pair requests that can mix together.
type MixpoolGroup struct {
	MixAmount    float64      `json:"mixAmount"`
	ScriptClass  string       `json:"scriptClass"`
	TxVersion    uint16       `json:"txVersion"`
	LockTime     uint32       `json:"lockTime"`
	PairingFlags uint8        `json:"pairingFlags"`
	Requests     int          `json:"requests"`
	Outputs      int          `json:"outputs"`
	Input        float64      `json:"input"`
	Mine         MixpoolTally `json:"mine"`
	EnoughPeers  bool         `json:"enoughPeers"`
}

// MixpoolRequest is one pair request, for the details view.
type MixpoolRequest struct {
	Hash      string  `json:"hash"`
	Identity  string  `json:"identity"`
	MixAmount float64 `json:"mixAmount"`
	Outputs   int     `json:"outputs"`
	Input     float64 `json:"input"`
	UTXOs     int     `json:"utxos"`
	Expiry    uint32  `json:"expiry"`
	Mine      bool    `json:"mine"`
}

// MixpoolSnapshot is the aggregate view of dcrd's mixpool.
type MixpoolSnapshot struct {
	Available    bool             `json:"available"`
	Reason       string           `json:"reason,omitempty"`
	Error        string           `json:"error,omitempty"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	EpochSeconds int64            `json:"epochSeconds"`
	NextEpoch    int64            `json:"nextEpoch"`
	MinPeers     int              `json:"minPeers"`
	Groups       []MixpoolGroup   `json:"groups"`
	Totals       MixpoolTally     `json:"totals"`
	Mine         MixpoolTally     `json:"mine"`
	Running      *MixpoolRunning  `json:"running,omitempty"`
	Requests     []MixpoolRequest `json:"requests,omitempty"`
}

// MixpoolRunning counts the requests of the round that started last and is
// still mixing. Pair requests name no round, so they stay in the pool until
// their mix spends them; they are kept out of the queue for the next round.
type MixpoolRunning struct {
	Epoch    int64        `json:"epoch"`
	Requests int          `json:"requests"`
	Outputs  int          `json:"outputs"`
	Input    float64      `json:"input"`
	Mine     MixpoolTally `json:"mine"`
}

// MixRound is a closed mix round: the pool as last seen before it started and
// what became of our requests in it.
type MixRound struct {
	Epoch    int64           `json:"epoch"`
	Groups   []MixRoundGroup `json:"groups"`
	Totals   MixpoolTally    `json:"totals"`
	Mine     MixpoolTally    `json:"mine"`
	Mixed    int             `json:"mixed"`
	NotMixed int             `json:"notMixed"`
	Pending  int             `json:"pending"`
}

// MixRoundGroup is one group of a closed round.
type MixRoundGroup struct {
	MixAmount   float64 `json:"mixAmount"`
	Requests    int     `json:"requests"`
	Mine        int     `json:"mine"`
	EnoughPeers bool    `json:"enoughPeers"`
}

// mixOutpoint is a pair request input; key drops the tree for lookups.
type mixOutpoint struct {
	txid string
	vout uint32
	tree int8
}

type outpointKey struct {
	txid string
	vout uint32
}

func (o mixOutpoint) key() outpointKey { return outpointKey{o.txid, o.vout} }

// ourRequest is a pair request whose inputs the active wallet has locked.
// value is what it mixes: one output of the group amount per message.
type ourRequest struct {
	hash      string
	value     dcrutil.Amount
	outpoints []mixOutpoint
	peers     int
}

// builtPool is one getmixpoolinfo result, aggregated.
type builtPool struct {
	// snap is the live view; requests of the running round sit in snap.Running.
	snap MixpoolSnapshot
	// round summarises every request as queued for NextEpoch.
	round MixRound
	// ours lists our requests, running ones included.
	ours []ourRequest
	// ready holds the hashes in groups with enough peers, all requests counted.
	ready map[string]bool
}

// buildMixpool aggregates a getmixpoolinfo result. locked holds the active
// wallet's locked outpoints; a request spending any of them is ours. running
// holds the hashes that went into the round started at runningEpoch.
func buildMixpool(now time.Time, raw rawMixpoolInfo, locked map[outpointKey]bool, running map[string]bool, runningEpoch int64) (builtPool, error) {
	b := builtPool{
		snap: MixpoolSnapshot{
			Available:    true,
			UpdatedAt:    now,
			EpochSeconds: raw.Epoch,
			NextEpoch:    raw.NextEpoch,
			MinPeers:     mixing.MinPeers,
			Groups:       []MixpoolGroup{},
			Requests:     []MixpoolRequest{},
		},
		round: MixRound{Epoch: raw.NextEpoch, Groups: []MixRoundGroup{}},
		ready: make(map[string]bool),
	}
	var totals, mine, allTotals, allMine, run, runMine tally
	for _, p := range raw.Pairings {
		amount, err := dcrutil.NewAmount(p.MixAmount)
		if err != nil {
			return builtPool{}, fmt.Errorf("mix amount %v: %w", p.MixAmount, err)
		}
		var group, groupMine, all, allGroupMine tally
		firstOurs := len(b.ours)
		hashes := make([]string, 0, len(p.PairRequests))
		for _, pr := range p.PairRequests {
			input, err := dcrutil.NewAmount(pr.InputValue)
			if err != nil {
				return builtPool{}, fmt.Errorf("input value %v: %w", pr.InputValue, err)
			}
			outpoints := make([]mixOutpoint, 0, len(pr.UTXOs))
			isMine := false
			for _, u := range pr.UTXOs {
				op := mixOutpoint{u.Txid, u.Vout, u.Tree}
				outpoints = append(outpoints, op)
				if locked[op.key()] {
					isMine = true
				}
			}
			hashes = append(hashes, pr.Hash)
			all.add(pr.MessageCount, input)
			allTotals.add(pr.MessageCount, input)
			if isMine {
				allGroupMine.add(pr.MessageCount, input)
				allMine.add(pr.MessageCount, input)
				b.ours = append(b.ours, ourRequest{hash: pr.Hash, value: amount * dcrutil.Amount(pr.MessageCount), outpoints: outpoints})
			}
			if running[pr.Hash] {
				run.add(pr.MessageCount, input)
				if isMine {
					runMine.add(pr.MessageCount, input)
				}
				continue
			}
			group.add(pr.MessageCount, input)
			totals.add(pr.MessageCount, input)
			if isMine {
				groupMine.add(pr.MessageCount, input)
				mine.add(pr.MessageCount, input)
			}
			b.snap.Requests = append(b.snap.Requests, MixpoolRequest{
				Hash:      pr.Hash,
				Identity:  pr.Identity,
				MixAmount: amount.ToCoin(),
				Outputs:   int(pr.MessageCount),
				Input:     input.ToCoin(),
				UTXOs:     len(pr.UTXOs),
				Expiry:    pr.Expiry,
				Mine:      isMine,
			})
		}
		enough := all.requests >= mixing.MinPeers
		if enough {
			for _, h := range hashes {
				b.ready[h] = true
			}
		}
		for i := firstOurs; i < len(b.ours); i++ {
			b.ours[i].peers = all.requests
		}
		b.round.Groups = append(b.round.Groups, MixRoundGroup{
			MixAmount:   amount.ToCoin(),
			Requests:    all.requests,
			Mine:        allGroupMine.requests,
			EnoughPeers: enough,
		})
		if group.requests == 0 {
			continue
		}
		g := group.view()
		b.snap.Groups = append(b.snap.Groups, MixpoolGroup{
			MixAmount:    amount.ToCoin(),
			ScriptClass:  p.ScriptClass,
			TxVersion:    p.TxVersion,
			LockTime:     p.LockTime,
			PairingFlags: p.PairingFlags,
			Requests:     g.Requests,
			Outputs:      g.Outputs,
			Input:        g.Input,
			Mine:         groupMine.view(),
			EnoughPeers:  g.Requests >= mixing.MinPeers,
		})
	}
	sort.SliceStable(b.snap.Groups, func(i, j int) bool {
		return b.snap.Groups[i].MixAmount > b.snap.Groups[j].MixAmount
	})
	sort.SliceStable(b.round.Groups, func(i, j int) bool {
		return b.round.Groups[i].MixAmount > b.round.Groups[j].MixAmount
	})
	sort.SliceStable(b.snap.Requests, func(i, j int) bool {
		x, y := b.snap.Requests[i], b.snap.Requests[j]
		if x.Mine != y.Mine {
			return x.Mine
		}
		return x.MixAmount > y.MixAmount
	})
	b.snap.Totals = totals.view()
	b.snap.Mine = mine.view()
	b.round.Totals = allTotals.view()
	b.round.Mine = allMine.view()
	if run.requests > 0 {
		r := run.view()
		b.snap.Running = &MixpoolRunning{
			Epoch:    runningEpoch,
			Requests: r.Requests,
			Outputs:  r.Outputs,
			Input:    r.Input,
			Mine:     runMine.view(),
		}
	}
	return b, nil
}

type mixEvent struct {
	level, msg string
}

type pendingReq struct {
	round     int64
	value     dcrutil.Amount
	outpoints []mixOutpoint
	peers     int
}

// mixTracker keeps the latest mixpool snapshot, the closed rounds and the
// state needed to tell what became of our requests.
type mixTracker struct {
	mu       sync.Mutex
	latest   MixpoolSnapshot
	rounds   []MixRound
	curEpoch int64
	open     *MixRound
	// ready is the open round's requests with enough peers; at the boundary
	// they become running until their mixes drain from the pool.
	ready        map[string]bool
	running      map[string]bool
	runningEpoch int64
	pending      map[string]*pendingReq
	wallet       string
}

func newMixTracker() *mixTracker {
	return &mixTracker{
		latest:  MixpoolSnapshot{Reason: MixpoolLoading, Groups: []MixpoolGroup{}},
		pending: make(map[string]*pendingReq),
	}
}

var mixTrack = newMixTracker()

// MixpoolLatest returns the most recent snapshot.
func MixpoolLatest() MixpoolSnapshot {
	mixTrack.mu.Lock()
	defer mixTrack.mu.Unlock()
	return mixTrack.latest
}

// MixpoolRounds returns the closed rounds kept in memory, oldest first.
func MixpoolRounds() []MixRound {
	mixTrack.mu.Lock()
	defer mixTrack.mu.Unlock()
	out := make([]MixRound, len(mixTrack.rounds))
	copy(out, mixTrack.rounds)
	return out
}

func (t *mixTracker) setUnavailable(now time.Time, reason, msg string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.latest = MixpoolSnapshot{UpdatedAt: now, Reason: reason, Error: msg, Groups: []MixpoolGroup{}}
}

// classifyMixpoolErr tells a dcrd without the RPC from one whose RPC failed
// and from a dcrd that could not be asked at all.
func classifyMixpoolErr(err error) (reason, msg string) {
	if isMethodNotFound(err) {
		return MixpoolUnsupported, ""
	}
	var rpcErr *dcrjson.RPCError
	if errors.As(err, &rpcErr) {
		return MixpoolErrored, rpcErr.Message
	}
	return MixpoolUnreachable, ""
}

// setWallet forgets our pending requests when the active wallet changes.
func (t *mixTracker) setWallet(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.wallet != name {
		t.wallet = name
		t.pending = make(map[string]*pendingReq)
	}
}

func (t *mixTracker) roundAt(epoch int64) *MixRound {
	for i := range t.rounds {
		if t.rounds[i].Epoch == epoch {
			return &t.rounds[i]
		}
	}
	return nil
}

// ingest folds a getmixpoolinfo result into the tracker and returns the
// events to record. spent reports whether an outpoint is spent, mempool
// included.
func (t *mixTracker) ingest(now time.Time, raw rawMixpoolInfo, locked map[outpointKey]bool, spent func(mixOutpoint) (bool, error)) ([]mixEvent, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Requests are queued for the round at NextEpoch, so an advance closes the
	// previous round with the last snapshot taken before it started.
	advance := t.curEpoch != 0 && raw.NextEpoch > t.curEpoch && t.open != nil
	running, runningEpoch := t.running, t.runningEpoch
	if advance {
		running, runningEpoch = t.ready, t.curEpoch
	}
	b, err := buildMixpool(now, raw, locked, running, runningEpoch)
	if err != nil {
		return nil, err
	}
	if advance {
		closed := *t.open
		closed.Pending = closed.Mine.Requests
		t.rounds = append(t.rounds, closed)
		if len(t.rounds) > mixpoolMaxRounds {
			t.rounds = t.rounds[len(t.rounds)-mixpoolMaxRounds:]
		}
	}
	t.running, t.runningEpoch = running, runningEpoch
	if b.snap.Running == nil {
		t.running = nil
	}
	t.curEpoch = raw.NextEpoch
	t.open = &b.round
	t.ready = b.ready
	t.latest = b.snap
	snap, ours := b.snap, b.ours
	var events []mixEvent

	var mixed, notMixed tally
	notMixedPeers := 0
	resolve := func(hash string, p *pendingReq, wasMixed bool) {
		if r := t.roundAt(p.round); r != nil && r.Pending > 0 {
			r.Pending--
			if wasMixed {
				r.Mixed++
			} else {
				r.NotMixed++
			}
		}
		if wasMixed {
			mixed.add(0, p.value)
		} else {
			notMixed.add(0, p.value)
			notMixedPeers = p.peers
		}
		delete(t.pending, hash)
	}

	inPool := make(map[string]bool, len(ours))
	var queued tally
	for _, r := range ours {
		inPool[r.hash] = true
		if p, ok := t.pending[r.hash]; ok {
			// Peers count only while the request waits for its round.
			if p.round == snap.NextEpoch {
				p.peers = r.peers
			}
			continue
		}
		// The same coins back in the pool under a new request means the
		// earlier round did not mix them.
		for hash, p := range t.pending {
			if p.round < snap.NextEpoch && sharesOutpoint(p.outpoints, r.outpoints) {
				resolve(hash, p, false)
			}
		}
		t.pending[r.hash] = &pendingReq{
			round:     snap.NextEpoch,
			value:     r.value,
			outpoints: r.outpoints,
			peers:     r.peers,
		}
		queued.add(0, r.value)
	}

	for hash, p := range t.pending {
		if inPool[hash] || p.round >= snap.NextEpoch {
			continue
		}
		if p.round < snap.NextEpoch-mixpoolPendingRounds*snap.EpochSeconds {
			delete(t.pending, hash)
			continue
		}
		state, ok := outpointsState(p.outpoints, locked, spent)
		if !ok {
			continue
		}
		resolve(hash, p, state)
	}

	if queued.requests > 0 {
		events = append(events, mixEvent{"info", fmt.Sprintf("Queued %s for the next round (%s)",
			plural(queued.requests, "request"), queued.input)})
	}
	if mixed.requests > 0 {
		events = append(events, mixEvent{"info", fmt.Sprintf("Mixed %s (%s)",
			plural(mixed.requests, "request"), mixed.input)})
	}
	if notMixed.requests > 0 {
		msg := fmt.Sprintf("%s (%s) not mixed in its round", plural(notMixed.requests, "request"), notMixed.input)
		if notMixedPeers < mixing.MinPeers {
			msg += fmt.Sprintf(": %d of %d peers", notMixedPeers, mixing.MinPeers)
		}
		events = append(events, mixEvent{"warn", msg})
	}
	return events, nil
}

// outpointsState reports whether a request's coins were mixed (all spent) or
// not (any unspent). ok is false while any is still locked, or a check failed.
func outpointsState(outpoints []mixOutpoint, locked map[outpointKey]bool, spent func(mixOutpoint) (bool, error)) (mixed, ok bool) {
	for _, op := range outpoints {
		if locked[op.key()] {
			return false, false
		}
	}
	for _, op := range outpoints {
		isSpent, err := spent(op)
		if err != nil {
			return false, false
		}
		if !isSpent {
			return false, true
		}
	}
	return true, true
}

func sharesOutpoint(a, b []mixOutpoint) bool {
	for _, x := range a {
		for _, y := range b {
			if x.key() == y.key() {
				return true
			}
		}
	}
	return false
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func isMethodNotFound(err error) bool {
	var rpcErr *dcrjson.RPCError
	return errors.As(err, &rpcErr) && rpcErr.Code == dcrjson.ErrRPCMethodNotFound.Code
}

func fetchMixpoolInfo(ctx context.Context) (rawMixpoolInfo, error) {
	var info rawMixpoolInfo
	if rpc.DcrdClient == nil {
		return info, errors.New("dcrd client not initialized")
	}
	raw, err := rpc.DcrdClient.RawRequest(ctx, "getmixpoolinfo", nil)
	if err != nil {
		return info, err
	}
	err = json.Unmarshal(raw, &info)
	return info, err
}

// walletLockedOutpoints lists the active wallet's locked outpoints; dcrwallet
// locks the coins it is mixing. A nil map means unknown.
func walletLockedOutpoints(ctx context.Context) map[outpointKey]bool {
	if rpc.WalletClient == nil {
		return nil
	}
	raw, err := rpc.WalletClient.RawRequest(ctx, "listlockunspent", nil)
	if err != nil {
		return nil
	}
	var rows []struct {
		Txid string `json:"txid"`
		Vout uint32 `json:"vout"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil
	}
	locked := make(map[outpointKey]bool, len(rows))
	for _, r := range rows {
		locked[outpointKey{r.Txid, r.Vout}] = true
	}
	return locked
}

// outpointSpent asks dcrd whether an outpoint is spent, mempool included.
func outpointSpent(ctx context.Context, op mixOutpoint) (bool, error) {
	if rpc.DcrdClient == nil {
		return false, errors.New("dcrd client not initialized")
	}
	params := make([]json.RawMessage, 0, 4)
	for _, v := range []any{op.txid, op.vout, op.tree, true} {
		p, err := json.Marshal(v)
		if err != nil {
			return false, err
		}
		params = append(params, p)
	}
	raw, err := rpc.DcrdClient.RawRequest(ctx, "gettxout", params)
	if err != nil {
		return false, err
	}
	return len(raw) == 0 || string(raw) == "null", nil
}

// StartMixpoolTracker polls dcrd's mixpool, keeps the latest snapshot and the
// round history, and records what became of our requests as mixer events.
func StartMixpoolTracker(ctx context.Context) {
	go func() {
		for {
			wait := mixpoolTick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
}

func mixpoolTick(ctx context.Context) time.Duration {
	if DcrdOff() {
		mixTrack.setUnavailable(time.Now(), MixpoolSPV, "the mixpool view needs the full node")
		return mixpoolPollUnreachable
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	raw, err := fetchMixpoolInfo(fetchCtx)
	now := time.Now()
	if err != nil {
		reason, msg := classifyMixpoolErr(err)
		mixTrack.setUnavailable(now, reason, msg)
		if reason == MixpoolUnsupported {
			return mixpoolPollUnsupported
		}
		return mixpoolPollUnreachable
	}
	locked := walletLockedOutpoints(fetchCtx)
	mixTrack.setWallet(ActiveWalletName())
	spent := func(op mixOutpoint) (bool, error) { return outpointSpent(fetchCtx, op) }
	events, err := mixTrack.ingest(now, raw, locked, spent)
	if err != nil {
		wlltLog.Warnf("mixpool: %v", err)
		mixTrack.setUnavailable(now, MixpoolErrored, err.Error())
		return mixpoolPollUnreachable
	}
	for _, ev := range events {
		recordMixerEvent(ev.level, ev.msg)
	}
	return mixpoolPoll
}
