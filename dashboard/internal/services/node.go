// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
	"dcrpulse/internal/utils"

	"decred.org/dcrwallet/v5/wallet"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/dcrutil/v4"
	chainjson "github.com/decred/dcrd/rpc/jsonrpc/types/v4"
	"github.com/decred/dcrd/wire"
)

// chainSnapshot fetches each value shared by several dashboard sections once
// per poll. Lazy, so a caller only pays for what it reads; the sync.Once makes
// it safe for the sections to share one concurrently.
type chainSnapshot struct {
	chainOnce sync.Once
	chainInfo *chainjson.GetBlockChainInfoResult
	chainErr  error

	peerOnce sync.Once
	peerInfo []chainjson.GetPeerInfoResult
	peerErr  error

	supplyOnce sync.Once
	coinSupply dcrutil.Amount
	supplyErr  error

	poolOnce  sync.Once
	poolValue dcrutil.Amount
	poolErr   error

	headerOnce sync.Once
	bestHdr    *chainjson.GetBlockHeaderVerboseResult
	headerErr  error
}

func (s *chainSnapshot) blockChainInfo(ctx context.Context) (*chainjson.GetBlockChainInfoResult, error) {
	s.chainOnce.Do(func() {
		c := rpc.DcrdClient
		if c == nil {
			s.chainErr = fmt.Errorf("dcrd client not available")
			return
		}
		s.chainInfo, s.chainErr = c.GetBlockChainInfo(ctx)
	})
	return s.chainInfo, s.chainErr
}

func (s *chainSnapshot) peers(ctx context.Context) ([]chainjson.GetPeerInfoResult, error) {
	s.peerOnce.Do(func() {
		c := rpc.DcrdClient
		if c == nil {
			s.peerErr = fmt.Errorf("dcrd client not available")
			return
		}
		s.peerInfo, s.peerErr = c.GetPeerInfo(ctx)
	})
	return s.peerInfo, s.peerErr
}

func (s *chainSnapshot) supply(ctx context.Context) (dcrutil.Amount, error) {
	s.supplyOnce.Do(func() {
		c := rpc.DcrdClient
		if c == nil {
			s.supplyErr = fmt.Errorf("dcrd client not available")
			return
		}
		s.coinSupply, s.supplyErr = c.GetCoinSupply(ctx)
	})
	return s.coinSupply, s.supplyErr
}

func (s *chainSnapshot) ticketPoolValue(ctx context.Context) (dcrutil.Amount, error) {
	s.poolOnce.Do(func() {
		c := rpc.DcrdClient
		if c == nil {
			s.poolErr = fmt.Errorf("dcrd client not available")
			return
		}
		s.poolValue, s.poolErr = c.GetTicketPoolValue(ctx)
	})
	return s.poolValue, s.poolErr
}

// bestHeader returns the best block's header.
func (s *chainSnapshot) bestHeader(ctx context.Context) (*chainjson.GetBlockHeaderVerboseResult, error) {
	s.headerOnce.Do(func() {
		c := rpc.DcrdClient
		if c == nil {
			s.headerErr = fmt.Errorf("dcrd client not available")
			return
		}
		info, err := s.blockChainInfo(ctx)
		if err != nil {
			s.headerErr = err
			return
		}
		hash, err := chainhash.NewHashFromStr(info.BestBlockHash)
		if err != nil {
			s.headerErr = fmt.Errorf("best block hash %q: %w", info.BestBlockHash, err)
			return
		}
		s.bestHdr, s.headerErr = c.GetBlockHeaderVerbose(ctx, hash)
	})
	return s.bestHdr, s.headerErr
}

const dashboardFetchTimeout = 10 * time.Second

// FetchDashboardData assembles the dashboard payload under a bounded timeout.
func FetchDashboardData() (*types.DashboardData, error) {
	return FetchDashboardDataContext(context.Background())
}

// FetchDashboardDataContext assembles the dashboard payload using ctx (capped
// at dashboardFetchTimeout). The sections are independent, so they run
// concurrently; one that fails is named in Degraded and left zeroed. Only a
// total failure returns an error.
func FetchDashboardDataContext(ctx context.Context) (*types.DashboardData, error) {
	if rpc.DcrdClient == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, dashboardFetchTimeout)
	defer cancel()
	snap := &chainSnapshot{}

	var (
		nodeStatus     *types.NodeStatus
		blockchainInfo *types.BlockchainInfo
		networkInfo    *types.NetworkInfo
		peers          []types.Peer
		supplyInfo     *types.SupplyInfo
		stakingInfo    *types.StakingInfo
		mempoolInfo    *types.MempoolInfo

		mu       sync.Mutex
		degraded []string
	)

	// Sections are recorded in a fixed order below, so Degraded stays stable
	// across polls regardless of which goroutine finishes first.
	section := func(name string, fn func() error) func() {
		return func() {
			if err := fn(); err != nil {
				mu.Lock()
				degraded = append(degraded, name)
				mu.Unlock()
				nodeLog.Warnf("Dashboard section %q failed: %v", name, err)
			}
		}
	}

	work := []struct {
		name string
		run  func()
	}{
		{"nodeStatus", section("nodeStatus", func() (err error) {
			nodeStatus, err = fetchNodeStatus(ctx, snap)
			return
		})},
		{"blockchainInfo", section("blockchainInfo", func() (err error) {
			blockchainInfo, err = fetchBlockchainInfo(ctx, snap)
			return
		})},
		{"networkInfo", section("networkInfo", func() (err error) {
			networkInfo, err = fetchNetworkInfo(ctx, snap)
			return
		})},
		{"peers", section("peers", func() (err error) {
			peers, err = fetchPeers(ctx, snap)
			return
		})},
		{"supplyInfo", section("supplyInfo", func() (err error) {
			supplyInfo, err = fetchSupplyInfo(ctx, snap)
			return
		})},
		{"stakingInfo", section("stakingInfo", func() (err error) {
			stakingInfo, err = fetchStakingInfo(ctx, snap)
			return
		})},
		{"mempoolInfo", section("mempoolInfo", func() (err error) {
			mempoolInfo, err = fetchMempoolInfo(ctx, snap)
			return
		})},
	}

	var wg sync.WaitGroup
	for _, w := range work {
		wg.Add(1)
		go func(name string, run func()) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					mu.Lock()
					degraded = append(degraded, name)
					mu.Unlock()
					nodeLog.Errorf("Dashboard section %q panicked: %v", name, r)
				}
			}()
			run()
		}(w.name, w.run)
	}
	wg.Wait()

	// getblockchaininfo backs four of the seven sections, so a transport failure
	// there means dcrd is not serving at all: report it as a daemon error rather
	// than a page of zeroed sections. Memoized, so this costs no extra RPC.
	if _, err := snap.blockChainInfo(ctx); err != nil && IsDaemonUnreachable(err) {
		return nil, err
	}

	data := &types.DashboardData{
		Peers:      peers,
		LastUpdate: time.Now(),
	}
	if nodeStatus != nil {
		data.NodeStatus = *nodeStatus
	}
	if blockchainInfo != nil {
		data.BlockchainInfo = *blockchainInfo
	}
	if networkInfo != nil {
		data.NetworkInfo = *networkInfo
	}
	if supplyInfo != nil {
		data.SupplyInfo = *supplyInfo
	}
	if stakingInfo != nil {
		data.StakingInfo = *stakingInfo
	}
	if mempoolInfo != nil {
		data.MempoolInfo = *mempoolInfo
	}

	// Report in the fixed order above, not completion order.
	for _, w := range work {
		for _, d := range degraded {
			if d == w.name {
				data.Degraded = append(data.Degraded, w.name)
				break
			}
		}
	}

	return data, nil
}

func fetchNodeStatus(ctx context.Context, snap *chainSnapshot) (*types.NodeStatus, error) {
	c := rpc.DcrdClient
	if c == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	// Get version info using version command
	versionInfo, err := c.Version(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get version: %v", err)
	}

	// Get blockchain info for accurate sync status
	chainInfo, err := snap.blockChainInfo(ctx)
	if err != nil {
		return nil, err
	}

	// Debug logging
	nodeLog.Debugf("Blockchain sync status - InitialBlockDownload: %v, Blocks: %d, Headers: %d, SyncHeight: %d, VerificationProgress: %f",
		chainInfo.InitialBlockDownload, chainInfo.Blocks, chainInfo.Headers, chainInfo.SyncHeight, chainInfo.VerificationProgress)

	s := syncFromChainInfo(chainInfo)
	return &types.NodeStatus{
		Status:       s.Status,
		SyncProgress: s.SyncProgress,
		Version:      fmt.Sprintf("v%d.%d.%d", versionInfo["dcrd"].Major, versionInfo["dcrd"].Minor, versionInfo["dcrd"].Patch),
		SyncPhase:    s.SyncPhase,
		SyncMessage:  s.SyncMessage,
	}, nil
}

func fetchBlockchainInfo(ctx context.Context, snap *chainSnapshot) (*types.BlockchainInfo, error) {
	info, err := snap.blockChainInfo(ctx)
	if err != nil {
		return nil, err
	}

	hdr, err := snap.bestHeader(ctx)
	if err != nil {
		return nil, err
	}

	// Estimate block time (time since last block)
	timeSinceBlock := time.Since(time.Unix(hdr.Time, 0))
	blockTime := fmt.Sprintf("%dm %ds", int(timeSinceBlock.Minutes()), int(timeSinceBlock.Seconds())%60)

	c := rpc.DcrdClient
	if c == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	// Fetch last 3 blocks for the recent blocks list
	recentBlocks := make([]types.RecentBlock, 0, 3)
	currentHeight := info.Blocks
	for i := int64(0); i < 3 && currentHeight-i >= 0; i++ {
		blockHash, err := c.GetBlockHash(ctx, currentHeight-i)
		if err != nil {
			nodeLog.Warnf("Failed to get block hash for height %d: %v", currentHeight-i, err)
			continue
		}

		header, err := c.GetBlockHeader(ctx, blockHash)
		if err != nil {
			nodeLog.Warnf("Failed to get block header for hash %s: %v", blockHash.String(), err)
			continue
		}

		recentBlocks = append(recentBlocks, types.RecentBlock{
			Height:    currentHeight - i,
			Hash:      blockHash.String(),
			Timestamp: header.Timestamp.Unix(),
		})
	}

	return &types.BlockchainInfo{
		BlockHeight: info.Blocks,
		BlockHash:   hdr.Hash,
		// Difficulty is the packed nBits target; DifficultyRatio is the readable one.
		Difficulty:   info.DifficultyRatio,
		ChainSize:    0, // Would need to calculate from disk usage
		BlockTime:    blockTime,
		RecentBlocks: recentBlocks,
	}, nil
}

func fetchNetworkInfo(ctx context.Context, snap *chainSnapshot) (*types.NetworkInfo, error) {
	c := rpc.DcrdClient
	if c == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	// Get peer count
	peerCount := 0
	peerInfo, err := snap.peers(ctx)
	if err == nil {
		peerCount = len(peerInfo)
	}

	// dcrd measures work over recent blocks; deriving this from difficulty
	// instead assumes blocks arrive exactly on target. Returns 0, not an error.
	hashrateStr := "N/A"
	networkHashPS := float64(0)

	hashPS, err := c.GetNetworkHashPS(ctx)
	if err == nil && hashPS > 0 {
		networkHashPS = float64(hashPS)
		hashrateStr = utils.FormatHashrate(networkHashPS)
	}

	return &types.NetworkInfo{
		PeerCount:     peerCount,
		Hashrate:      hashrateStr,
		NetworkHashPS: networkHashPS,
	}, nil
}

// torProxyIPs resolves the Tor container's IPs, to flag INBOUND onion peers:
// Tor terminates inbound connections at the local tor proxy, so the daemon
// reports the source as the tor container's docker IP rather than a .onion.
// (Outbound onion peers carry a .onion addr directly.)
func torProxyIPs() map[string]bool {
	ips := map[string]bool{}
	if torHost := os.Getenv("TOR_PROXY_IP"); torHost != "" {
		if addrs, err := net.LookupHost(torHost); err == nil {
			for _, ip := range addrs {
				ips[ip] = true
			}
		}
	}
	return ips
}

func fetchPeers(ctx context.Context, snap *chainSnapshot) ([]types.Peer, error) {
	peerInfo, err := snap.peers(ctx)
	if err != nil {
		return nil, err
	}

	peers := make([]types.Peer, 0, len(peerInfo))
	now := time.Now().Unix()

	torIPs := torProxyIPs()

	for i, p := range peerInfo {
		// Convert pingtime from microseconds to milliseconds
		latency := fmt.Sprintf("%.0fms", float64(p.PingTime)/1000)

		// Calculate connection time
		connDuration := now - p.ConnTime
		connTime := utils.FormatDuration(connDuration)

		// Calculate total traffic in MB
		totalBytes := p.BytesSent + p.BytesRecv
		traffic := utils.FormatTraffic(totalBytes)

		// Extract version from subver string (e.g., "/dcrwire:1.0.0/dcrd:2.0.5/" -> "2.0.5")
		version := utils.ExtractDcrdVersion(p.SubVer)

		// Outbound onion peers carry a .onion addr; inbound onion peers arrive via
		// the local tor proxy, so dcrd sees the tor container's IP instead.
		tor := strings.Contains(p.Addr, ".onion")
		if !tor && p.Inbound {
			if host, _, serr := net.SplitHostPort(p.Addr); serr == nil && torIPs[host] {
				tor = true
			}
		}

		peers = append(peers, types.Peer{
			ID:         i + 1,
			Address:    p.Addr,
			Protocol:   "TCP",
			Latency:    latency,
			ConnTime:   connTime,
			Traffic:    traffic,
			Version:    version,
			IsSyncNode: p.SyncNode,
			Inbound:    p.Inbound,
			Tor:        tor,
		})
	}

	return peers, nil
}

// formatDuration formats a duration in seconds to a human-readable string

func fetchSupplyInfo(ctx context.Context, snap *chainSnapshot) (*types.SupplyInfo, error) {
	c := rpc.DcrdClient
	if c == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	// Get real circulating supply from dcrd - direct RPC method
	// Nil means dcrd could not supply the figure, which is distinct from zero.
	var circulatingSupply, stakedSupply, treasuryBalance *float64
	stakedPercent := float64(0)

	// Check if node is fully synced before calling TicketPoolValue
	chainInfo, err := snap.blockChainInfo(ctx)
	isSynced := err == nil && !chainInfo.InitialBlockDownload

	coinSupply, err := snap.supply(ctx)
	if err == nil && coinSupply > 0 {
		coinSupplyDCR := coinSupply.ToCoin()
		circulatingSupply = &coinSupplyDCR

		// Calculate staked supply from ticket pool
		// Only call GetTicketPoolValue if node is fully synced to avoid nil pointer panic during initial sync
		if isSynced {
			ticketPoolValue, err := snap.ticketPoolValue(ctx)
			if err == nil && ticketPoolValue > 0 {
				lockedDCR := ticketPoolValue.ToCoin()
				stakedSupply = &lockedDCR

				if coinSupplyDCR > 0 {
					stakedPercent = (lockedDCR / coinSupplyDCR) * 100
				}
			}
		}
	}

	// Get treasury balance - direct RPC method
	// Pass nil for hash (gets latest) and false for verbose
	treasuryBalanceResult, err := c.GetTreasuryBalance(ctx, nil, false)
	if err == nil && treasuryBalanceResult.Balance > 0 {
		// Balance is atoms; dcrutil holds the authoritative AtomsPerCoin.
		treasuryDCR := dcrutil.Amount(treasuryBalanceResult.Balance).ToCoin()
		treasuryBalance = &treasuryDCR
	}

	return &types.SupplyInfo{
		CirculatingSupply: circulatingSupply,
		StakedSupply:      stakedSupply,
		StakedPercent:     stakedPercent,
		ExchangeRate:      "N/A", // Requires external API
		TreasurySize:      treasuryBalance,
		MixedPercent:      "N/A", // Requires mixer statistics
	}, nil
}

func fetchStakingInfo(ctx context.Context, snap *chainSnapshot) (*types.StakingInfo, error) {
	c := rpc.DcrdClient
	if c == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	// Check if node is fully synced before calling TicketPoolValue
	chainInfo, err := snap.blockChainInfo(ctx)
	isSynced := err == nil && !chainInfo.InitialBlockDownload

	// Get stake difficulty (ticket price)
	ticketPrice := float64(0)
	nextTicketPrice := float64(0)

	diff, err := c.GetStakeDifficulty(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get stake difficulty: %v", err)
	}
	ticketPrice = diff.CurrentStakeDifficulty

	// Get estimated next ticket price based on current pool size
	if estimate, err := c.EstimateStakeDiff(ctx, nil); err == nil {
		nextTicketPrice = estimate.Expected
	}

	// PoolSize is the live ticket count; the pool itself is tens of
	// thousands of hashes.
	poolSize := uint32(0)
	if header, err := snap.bestHeader(ctx); err == nil {
		poolSize = header.PoolSize
	}

	// Get ticket pool value (total locked DCR) - direct RPC method
	// Returns dcrutil.Amount which needs to be converted to float64 DCR
	// Only call GetTicketPoolValue if node is fully synced to avoid nil pointer panic during initial sync
	lockedDCR := float64(0)
	if isSynced {
		poolValue, err := snap.ticketPoolValue(ctx)
		if err == nil {
			lockedDCR = poolValue.ToCoin()
		}
	}

	// Get total coin supply for participation rate calculation - direct RPC method
	// Returns dcrutil.Amount which needs to be converted to float64 DCR
	participationRate := float64(0)
	coinSupply, err := snap.supply(ctx)
	if err == nil && coinSupply > 0 {
		// Calculate participation rate as percentage of total supply
		coinSupplyDCR := coinSupply.ToCoin()
		participationRate = (lockedDCR / coinSupplyDCR) * 100
	}

	return &types.StakingInfo{
		TicketPrice:       ticketPrice,
		NextTicketPrice:   nextTicketPrice,
		PoolSize:          poolSize,
		LockedDCR:         lockedDCR,
		ParticipationRate: participationRate,
		AllMempoolTix:     0, // Would need livetickets/missedtickets commands
		Immature:          0, // Not available from dcrd alone
		Live:              poolSize,
		Voted:             0, // Would need block analysis
		Missed:            0, // Would need missedtickets command
		Revoked:           0, // Would need block analysis
	}, nil
}

func fetchMempoolInfo(ctx context.Context, _ *chainSnapshot) (*types.MempoolInfo, error) {
	c := rpc.DcrdClient
	if c == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	// Use getmempoolinfo RPC to get actual mempool statistics
	result, err := c.RawRequest(ctx, "getmempoolinfo", []json.RawMessage{})
	if err != nil {
		nodeLog.Warnf("Failed to get mempool info: %v", err)
		// If mempool query fails (e.g., during sync), return empty mempool
		return &types.MempoolInfo{}, nil
	}

	// Parse the getmempoolinfo response
	type MempoolInfoResponse struct {
		Size  int    `json:"size"`  // Number of transactions
		Bytes uint64 `json:"bytes"` // Total size in bytes
	}

	var mempoolResp MempoolInfoResponse
	if err := json.Unmarshal(result, &mempoolResp); err != nil {
		nodeLog.Warnf("Failed to unmarshal mempool info: %v", err)
		return &types.MempoolInfo{}, nil
	}

	// Analyze mempool transactions to categorize staking transactions
	tickets, votes, revocations, regular, coinjoins := analyzeMempoolTransactions(ctx)

	return &types.MempoolInfo{
		Size:           uint64(mempoolResp.Size),
		Bytes:          mempoolResp.Bytes,
		TxCount:        mempoolResp.Size,
		TotalFee:       0, // Not available from getmempoolinfo
		AverageFeeRate: 0, // Not available from getmempoolinfo
		Tickets:        tickets,
		Votes:          votes,
		Revocations:    revocations,
		RegularTxs:     regular,
		CoinJoinTxs:    coinjoins,
	}, nil
}

// maxCoinJoinScan bounds the only per-transaction work left in the mempool
// pass, so a flooded mempool cannot stall the dashboard poll.
const maxCoinJoinScan = 100

// analyzeMempoolTransactions counts the mempool by transaction type. dcrd
// classifies by consensus type, so only the CoinJoin heuristic still needs a
// transaction's outputs, and only for regular ones.
func analyzeMempoolTransactions(ctx context.Context) (tickets, votes, revocations, regular, coinjoins int) {
	// The hashes are kept, not just counted: the same listing that gives the
	// count is what the transaction cache is pruned against below.
	listing := func(txType chainjson.GetRawMempoolTxTypeCmd) []*chainhash.Hash {
		hashes, err := mempoolHashes(ctx, txType)
		if err != nil {
			nodeLog.Warnf("Failed to read the %s mempool: %v", txType, err)
			return nil
		}
		return hashes
	}

	ticketHashes := listing(chainjson.GRMTickets)
	voteHashes := listing(chainjson.GRMVotes)
	revocationHashes := listing(chainjson.GRMRevocations)
	tickets, votes, revocations = len(ticketHashes), len(voteHashes), len(revocationHashes)

	// Each count is the daemon's own, so a treasury transaction is neither a
	// staking one nor a regular one and is simply not among these. The card
	// therefore does not account for every transaction the mempool holds.
	regularHashes, err := mempoolHashes(ctx, chainjson.GRMRegular)
	if err != nil {
		nodeLog.Warnf("Failed to read the regular mempool: %v", err)
		return tickets, votes, revocations, 0, 0
	}
	regular = len(regularHashes)

	// Prune to what this pass saw. The four filtered sets leave out treasury
	// transactions, so a mempool tspend the explorer cached is dropped here and
	// refetched once by that page - cheap, and tspends are rare.
	retainMempoolTxs(ticketHashes, voteHashes, revocationHashes, regularHashes)

	// CoinJoins are a subset of the regular transactions and the one thing
	// dcrd cannot label, so only those are still read one by one.
	if len(regularHashes) > maxCoinJoinScan {
		regularHashes = regularHashes[:maxCoinJoinScan]
	}
	raws, _ := mempoolRawTxs(ctx, regularHashes)
	for _, tx := range raws {
		if tx != nil && isCoinJoinHex(tx.Hex) {
			coinjoins++
		}
	}

	return tickets, votes, revocations, regular - coinjoins, coinjoins
}

// isCoinJoinHex reports whether a serialized transaction may be a CSPP mix,
// by dcrwallet's own test.
func isCoinJoinHex(txHex string) bool {
	b, err := hex.DecodeString(txHex)
	if err != nil {
		return false
	}
	var mtx wire.MsgTx
	if err := mtx.FromBytes(b); err != nil {
		return false
	}
	isMix, _, _ := wallet.PossibleCoinJoin(&mtx)
	return isMix
}
