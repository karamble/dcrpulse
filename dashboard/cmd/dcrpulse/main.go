// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/mux"

	"dcrpulse/internal/alerts"
	"dcrpulse/internal/auth"
	"dcrpulse/internal/config"
	"dcrpulse/internal/handlers"
	dcrlog "dcrpulse/internal/log"
	"dcrpulse/internal/mcp"
	"dcrpulse/internal/middleware"
	"dcrpulse/internal/msig"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
	"dcrpulse/internal/timestamp"
)

var dcrpLog = dcrlog.DCRP

//go:embed web/dist
var embeddedFiles embed.FS

// inlineScriptRe matches bare inline <script> blocks in index.html. The app
// bundle is loaded via <script type="module" src=...> and is not matched.
var inlineScriptRe = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

func main() {
	// Open the dashboard's rotated log file before anything else logs.
	// Subsystem loggers keep writing to stdout without it, so a failure only
	// costs the file copy and must not stop a wallet dashboard from booting.
	if err := dcrlog.InitRotator(config.DashboardLogPath()); err != nil {
		fmt.Fprintf(os.Stderr, "dashboard log file unavailable: %v\n", err)
	}
	if err := dcrlog.SetDebugLevel(getEnv("DCRPULSE_LOG_LEVEL", "info")); err != nil {
		fmt.Fprintf(os.Stderr, "DCRPULSE_LOG_LEVEL: %v\n", err)
		os.Exit(1)
	}
	// Anything reaching for the standard logger, net/http included, still
	// lands in the file.
	dcrlog.RedirectStdLog(dcrlog.DCRP)

	// The background loops run until the shutdown below has relocked the
	// wallet; the signal only starts that shutdown.
	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()

	// Alerts fanout: nudge every open session over the BR event bus so the
	// pill refetches without a socket of its own. The payload is deliberately
	// empty (the bus reaches all sessions); clients refetch over
	// authenticated HTTP.
	alerts.SetNotify(func() {
		services.PublishBisonrelayEvent("alerts", json.RawMessage("{}"))
	})
	services.StartDiskAlerts(rootCtx)

	// Load dcrd configuration from environment variables
	dcrdConfig := rpc.Config{
		RPCHost:     getEnv("DCRD_RPC_HOST", "localhost"),
		RPCPort:     getEnv("DCRD_RPC_PORT", "9109"),
		RPCUser:     getEnv("DCRD_RPC_USER", ""),
		RPCPassword: getEnv("DCRD_RPC_PASS", ""),
		RPCCert:     getEnv("DCRD_RPC_CERT", ""),
	}

	// Try to initialize dcrd RPC client if credentials are provided
	if dcrdConfig.RPCUser != "" && dcrdConfig.RPCPassword != "" {
		if err := rpc.InitDcrdClient(dcrdConfig); err != nil {
			dcrpLog.Warnf("Could not connect to dcrd on startup: %v", err)
			dcrpLog.Warn("RPC connection can be configured via API")
		}
		// Seed + push dcrd sync progress, refreshed on block-connected
		// notifications (websocket) instead of a fixed poll interval. Runs
		// even when the initial connect failed: its safety ticker keeps
		// evaluating the node alert conditions (dcrd_unreachable) while dcrd
		// is down, and RefreshNodeSync tolerates a nil client.
		services.StartNodeSync(rootCtx)
		go superviseDcrdNotify(rootCtx, dcrdConfig)
	} else {
		dcrpLog.Info("No dcrd RPC credentials provided. Use /api/connect endpoint to configure.")
	}

	// Load dcrwallet configuration from environment variables
	walletConfig := rpc.Config{
		RPCHost:     getEnv("DCRWALLET_RPC_HOST", "localhost"),
		RPCPort:     getEnv("DCRWALLET_RPC_PORT", "9110"),
		RPCUser:     getEnv("DCRWALLET_RPC_USER", ""),
		RPCPassword: getEnv("DCRWALLET_RPC_PASS", ""),
		RPCCert:     getEnv("DCRWALLET_RPC_CERT", ""),
	}

	// Try to initialize wallet RPC client if credentials are provided
	if walletConfig.RPCUser != "" && walletConfig.RPCPassword != "" {
		if err := rpc.InitWalletClient(walletConfig); err != nil {
			dcrpLog.Warnf("Could not connect to dcrwallet on startup: %v", err)
			dcrpLog.Warn("Wallet features will be unavailable")
		}
	} else {
		dcrpLog.Info("No dcrwallet RPC credentials provided. Wallet features disabled.")
	}

	// Initialize wallet gRPC client for streaming
	grpcConfig := rpc.GrpcConfig{
		GrpcHost: getEnv("DCRWALLET_RPC_HOST", "localhost"),
		GrpcPort: getEnv("DCRWALLET_GRPC_PORT", "9111"),
		GrpcCert: getEnv("DCRWALLET_RPC_CERT", ""),
	}

	// Restore the active wallet selection (or default to the legacy wallet on
	// upgraded deployments) before the sync supervisor starts.
	services.SeedActiveWallet()

	if grpcConfig.GrpcCert != "" {
		if err := rpc.InitWalletGrpcClient(grpcConfig); err != nil {
			dcrpLog.Warnf("Could not connect to dcrwallet gRPC on startup: %v", err)
			dcrpLog.Warn("Streaming features will attach once it connects")
		}
		// Started even when the dial failed: each tolerates a nil client and
		// picks one up when a wallet switch re-dials.
		//
		// Supervise RpcSync from dcrd. Resumes automatically when the
		// wallet is loaded, reconnects with backoff if the stream dies.
		go superviseRpcSync(rootCtx)
		go services.WatchChainHandover(rootCtx)
		// Re-lock accounts left unlocked by a subsystem that is no longer
		// running, which a restart would otherwise leave open indefinitely.
		services.StartAccountLockMonitor(rootCtx)
		services.StartTransactionWatcher(rootCtx)
		services.StartTicketWatcher(rootCtx)
	} else {
		dcrpLog.Info("No gRPC certificate provided. Streaming features disabled.")
	}

	// Best-effort dcrlnd connection. dcrlnd may still be locked or
	// uninitialised at this point; failures are logged and the
	// dashboard re-tries on demand via ReinitDcrlndClient.
	// Dial each downstream service with the ACTIVE wallet's per-wallet cert
	// paths (the default wallet resolves to the legacy paths).
	activeWallet := services.CurrentWalletName()
	dcrlndCfg := rpc.DcrlndConfig{
		GrpcHost:     getEnv("DCRLND_HOST", "dcrlnd"),
		GrpcPort:     getEnv("DCRLND_GRPC_PORT", "10009"),
		TLSCertPath:  config.DcrlndTLSCert(activeWallet),
		MacaroonPath: config.DcrlndMacaroon(activeWallet),
	}
	if err := rpc.InitDcrlndClient(dcrlndCfg); err != nil {
		dcrpLog.Warnf("dcrlnd init: %v", err)
	}
	services.StartLightningWatcher(rootCtx)

	// brclientd clientrpc config. The cert pair is owned by brclientd and
	// mounted read-only into this container; lazy init means the dashboard
	// starts even before brclientd has provisioned its identity and certs.
	brServerCert, brClientCert, brClientKey := services.BrclientdDaemonCertPaths(context.Background())
	rpc.InitBrclientdConfig(rpc.BrclientdConfig{
		Host:           getEnv("BRCLIENTD_HOST", "brclientd"),
		Port:           getEnv("BRCLIENTD_PORT", "7676"),
		StatusPort:     getEnv("BRCLIENTD_STATUS_PORT", "7677"),
		ServerCertPath: brServerCert,
		ClientCertPath: brClientCert,
		ClientKeyPath:  brClientKey,
	})

	// dcrdex (bisonw) backend-only RPC config. The RPC cert is owned by the
	// dcrdex container and mounted read-only here; the client is built lazily
	// because bisonw generates the cert on first run.
	rpc.InitDcrdexConfig(rpc.DcrdexConfig{
		Host:       getEnv("DCRDEX_RPC_HOST", "dcrdex"),
		Port:       getEnv("DCRDEX_RPC_PORT", "5757"),
		User:       getEnv("DCRDEX_RPC_USER", "dcrdex"),
		Pass:       getEnv("DCRDEX_RPC_PASS", "dcrdexpass"),
		CertPath:   config.DcrdexCert(activeWallet),
		WSPort:     getEnv("DCRDEX_WS_PORT", "5758"),
		WSCertPath: config.DcrdexWSCert(activeWallet),
	})
	services.StartDexWatcher(rootCtx)

	// Tail dcrwallet's log file for mixer-relevant entries; pushes them into
	// the same ring buffer the /wallet/privacy/events WebSocket reads from.
	services.StartWalletLogTail()

	// Poll dcrd's mixpool for the Privacy tab's queue and round history.
	services.StartMixpoolTracker(rootCtx)

	// Background refresh of the Bison Relay peer-preset cache used by the
	// Channels tab's open-channel form.
	services.StartBrseederRefresh()

	// Load the optional dashboard app-password gate (off unless configured)
	// before starting brclientd notification streams so the BR-MCP bridge cannot
	// remain active when no app password is enabled. An unreadable config locks
	// the API rather than leaving it open.
	if err := auth.Init(); err != nil {
		dcrpLog.Errorf("dashboard locked: app-password config could not be loaded: %v", err)
	}
	services.SetBRMCPPasswordAllowed(func() bool {
		return auth.Enabled() || auth.Locked()
	})
	if !auth.Enabled() && !auth.Locked() {
		go func() {
			gctx, cancel := context.WithTimeout(rootCtx, 10*time.Second)
			defer cancel()
			services.EnforceBRMCPPasswordGate(gctx)
		}()
	}

	// Persistent WS subscriptions to brclientd for chat / KX / GC events.
	services.StartBisonrelayStreams(rootCtx)
	services.StartBrclientdNotifs(rootCtx)

	// Shared-wallet coordination frames arrive as typed "msig" events on
	// the same notification pipeline. The ladder's deferred rescans ride
	// the handlers' gRPC rescan starter.
	msig.SetRescanner(handlers.StartWalletRescan)
	msig.StartEngine(rootCtx)

	// Background poller that advances dcrtime timestamp records to "anchored" as
	// the public dcrtime server commits their digests to the chain.
	timestamp.StartWorker(rootCtx)

	// Setup router
	r := mux.NewRouter()
	r.Use(middleware.SecurityHeaders)

	// The upload routes stream their body to brclientd and each applies its own,
	// far larger cap; the router-wide one has to stand aside rather than be
	// raised, because the outer reader is the one that would trip. Registered
	// below at /br/backup/restore, /br/files/send, /br/files/add and
	// /br/store/files/upload. The Politeia archive import decodes its file one
	// proposal at a time and verifies each.
	uploadRoutes := map[string]bool{
		"/api/br/backup/restore":                true,
		"/api/br/files/send":                    true,
		"/api/br/files/add":                     true,
		"/api/br/store/files/upload":            true,
		"/api/wallet/governance/archive/import": true,
	}

	// API routes. The body cap is Bison Relay's payload maximum on the protocol
	// version servers ship with: the largest legitimate JSON body on this surface
	// is a BR message, and anything bigger could not be delivered anyway.
	api := r.PathPrefix("/api").Subrouter()
	api.Use(middleware.RequireSameOrigin,
		middleware.LimitJSONBody(rpc.BRMaxPayloadBytesV0, uploadRoutes),
		auth.RequireAuth,
		handlers.RequireFullNode)

	// Dashboard app-password (optional). /auth/status + /auth/login are exempt
	// from RequireAuth so the user can reach the login handshake; every other
	// /api route is gated once the password is enabled.
	api.HandleFunc("/auth/status", handlers.AuthStatusHandler).Methods("GET")
	api.Handle("/auth/login",
		middleware.RateLimit("auth-login", time.Second, 5)(
			http.HandlerFunc(handlers.AuthLoginHandler))).Methods("POST")
	api.HandleFunc("/auth/setup", handlers.AuthSetupHandler).Methods("POST")
	api.HandleFunc("/auth/skip-setup", handlers.AuthSkipSetupHandler).Methods("POST")
	api.HandleFunc("/auth/logout", handlers.AuthLogoutHandler).Methods("POST")
	api.Handle("/auth/change",
		middleware.RateLimit("auth-verify", time.Second, 5)(
			http.HandlerFunc(handlers.AuthChangeHandler))).Methods("POST")
	api.Handle("/auth/disable",
		middleware.RateLimit("auth-verify", time.Second, 5)(
			http.HandlerFunc(handlers.AuthDisableHandler))).Methods("POST")

	// DCRDEX routes
	api.HandleFunc("/dcrdex/status", handlers.GetDcrdexStatusHandler).Methods("GET")
	api.Handle("/dcrdex/init",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.InitDcrdexHandler))).Methods("POST")
	api.Handle("/dcrdex/unlock",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.UnlockDcrdexHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/lock", handlers.LockDcrdexHandler).Methods("POST")
	api.Handle("/dcrdex/wallet",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.CreateDcrdexWalletHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/wallet", handlers.GetDcrdexWalletHandler).Methods("GET")
	api.HandleFunc("/dcrdex/exchanges", handlers.GetDcrdexExchangesHandler).Methods("GET")
	api.HandleFunc("/dcrdex/wallets", handlers.GetDcrdexWalletsHandler).Methods("GET")
	api.HandleFunc("/dcrdex/account", handlers.GetDcrdexAccountHandler).Methods("GET")
	api.HandleFunc("/dcrdex/bondopts", handlers.SetDcrdexBondOptionsHandler).Methods("POST")
	api.HandleFunc("/dcrdex/dexconfig", handlers.GetDcrdexConfigHandler).Methods("GET")
	api.HandleFunc("/dcrdex/postbond", handlers.PostDcrdexBondHandler).Methods("POST")
	api.HandleFunc("/dcrdex/postbond/status", handlers.PostDcrdexBondStatusHandler).Methods("GET")
	api.HandleFunc("/dcrdex/bondsfeebuffer", handlers.GetDcrdexBondsFeeBufferHandler).Methods("GET")
	api.HandleFunc("/dcrdex/ws", handlers.DcrdexWSHandler).Methods("GET")
	api.HandleFunc("/dcrdex/notify", handlers.DcrdexNotifyWSHandler).Methods("GET")
	api.HandleFunc("/dcrdex/myorders", handlers.GetDcrdexMyOrdersHandler).Methods("GET")
	api.HandleFunc("/dcrdex/orders", handlers.GetDcrdexOrdersHandler).Methods("POST")
	api.HandleFunc("/dcrdex/order", handlers.GetDcrdexSingleOrderHandler).Methods("POST")
	api.HandleFunc("/dcrdex/cancel", handlers.CancelDcrdexOrderHandler).Methods("POST")
	api.HandleFunc("/dcrdex/order/preaccelerate", handlers.PreDcrdexAccelerateHandler).Methods("POST")
	api.HandleFunc("/dcrdex/order/acceleration-estimate", handlers.DcrdexAccelerationEstimateHandler).Methods("POST")
	api.Handle("/dcrdex/order/accelerate",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.AccelerateDcrdexOrderHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/actions", handlers.GetDcrdexActionsHandler).Methods("GET")
	api.HandleFunc("/dcrdex/actions/take", handlers.TakeDcrdexActionHandler).Methods("POST")
	api.HandleFunc("/dcrdex/trade", handlers.PlaceDcrdexOrderHandler).Methods("POST")
	api.HandleFunc("/dcrdex/preorder", handlers.PreDcrdexOrderHandler).Methods("POST")
	api.HandleFunc("/dcrdex/maxbuy", handlers.MaxDcrdexBuyHandler).Methods("POST")
	api.HandleFunc("/dcrdex/maxsell", handlers.MaxDcrdexSellHandler).Methods("POST")
	api.HandleFunc("/dcrdex/assets", handlers.GetDcrdexAssetsHandler).Methods("GET")
	api.Handle("/dcrdex/wallet/create",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.CreateDcrdexAssetWalletHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/txs", handlers.GetDcrdexWalletTxsHandler).Methods("GET")
	api.Handle("/dcrdex/wallet/send",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.SendDcrdexWalletHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/txfee", handlers.EstimateDcrdexSendFeeHandler).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/open", handlers.OpenDcrdexWalletHandler).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/close", handlers.CloseDcrdexWalletHandler).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/toggle", handlers.ToggleDcrdexWalletHandler).Methods("POST")
	api.Handle("/dcrdex/wallet/rescan",
		middleware.DexRescan.Middleware()(
			http.HandlerFunc(handlers.RescanDcrdexWalletHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/new-address", handlers.NewDexDepositAddressHandler).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/address-used", handlers.DexAddressUsedHandler).Methods("GET")
	api.HandleFunc("/dcrdex/wallet/peers", handlers.GetDcrdexWalletPeersHandler).Methods("GET")
	api.HandleFunc("/dcrdex/wallet/peers", handlers.AddDcrdexWalletPeerHandler).Methods("POST")
	api.HandleFunc("/dcrdex/wallet/peers", handlers.RemoveDcrdexWalletPeerHandler).Methods("DELETE")
	api.HandleFunc("/dcrdex/notifications", handlers.GetDcrdexNotificationsHandler).Methods("GET")
	api.HandleFunc("/dcrdex/rates", handlers.GetDcrdexRatesHandler).Methods("GET")
	api.HandleFunc("/dcrdex/rate-sources", handlers.GetDcrdexRateSourcesHandler).Methods("GET")
	api.HandleFunc("/dcrdex/rate-sources", handlers.SaveDcrdexRateSourcesHandler).Methods("POST")
	api.Handle("/dcrdex/seed",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.ExportDcrdexSeedHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/seed/backed-up", handlers.MarkDcrdexSeedBackedUpHandler).Methods("POST")
	api.Handle("/dcrdex/discover-account",
		middleware.DexDiscover.Middleware()(
			http.HandlerFunc(handlers.DiscoverDcrdexAccountHandler))).Methods("POST")
	api.HandleFunc("/dcrdex/mm/status", handlers.GetDcrdexMMStatusHandler).Methods("GET")
	api.HandleFunc("/dcrdex/mm/marketreport", handlers.GetDcrdexMMMarketReportHandler).Methods("GET")
	api.HandleFunc("/dcrdex/mm/runlogs", handlers.GetDcrdexMMRunLogsHandler).Methods("GET")
	api.HandleFunc("/dcrdex/mm/archivedruns", handlers.GetDcrdexMMArchivedRunsHandler).Methods("GET")
	api.HandleFunc("/dcrdex/mm/config", handlers.UpdateDcrdexMMBotConfigHandler).Methods("POST")
	api.HandleFunc("/dcrdex/mm/config/remove", handlers.RemoveDcrdexMMBotConfigHandler).Methods("POST")
	api.HandleFunc("/dcrdex/mm/cexconfig", handlers.UpdateDcrdexMMCexConfigHandler).Methods("POST")
	api.HandleFunc("/dcrdex/mm/start", handlers.StartDcrdexMMBotHandler).Methods("POST")
	api.HandleFunc("/dcrdex/mm/stop", handlers.StopDcrdexMMBotHandler).Methods("POST")
	api.HandleFunc("/dcrdex/mm/availablebalances", handlers.GetDcrdexMMAvailableBalancesHandler).Methods("GET")
	api.HandleFunc("/dcrdex/mm/running/config", handlers.UpdateDcrdexMMRunningBotCfgHandler).Methods("POST")
	api.HandleFunc("/dcrdex/mm/running/inventory", handlers.UpdateDcrdexMMRunningBotInventoryHandler).Methods("POST")

	// Node/dcrd routes
	api.HandleFunc("/health", handlers.HealthCheckHandler).Methods("GET")
	api.HandleFunc("/dashboard", handlers.GetDashboardDataHandler).Methods("GET")
	api.HandleFunc("/node/sync/stream", handlers.StreamNodeSyncHandler).Methods("GET")

	// Multi-wallet routes. select/create/delete relaunch the dcrwallet daemon,
	// so they are rate limited like other daemon-cycling endpoints.
	api.HandleFunc("/wallets", handlers.ListWalletsHandler).Methods("GET")
	api.Handle("/wallets/select",
		middleware.RateLimit("wallet-select", 5*time.Second, 1)(
			http.HandlerFunc(handlers.SelectWalletHandler))).Methods("POST")
	api.Handle("/wallets/create",
		middleware.RateLimit("wallet-create", 5*time.Second, 1)(
			http.HandlerFunc(handlers.CreateNamedWalletHandler))).Methods("POST")
	api.Handle("/wallets/delete",
		middleware.RateLimit("wallet-delete", 5*time.Second, 1)(
			http.HandlerFunc(handlers.DeleteWalletHandler))).Methods("POST")
	api.HandleFunc("/wallet/close", handlers.CloseWalletHandler).Methods("POST")

	// Wallet routes
	api.HandleFunc("/wallet/exists", handlers.WalletExistsHandler).Methods("GET")
	api.HandleFunc("/wallet/loaded", handlers.WalletLoadedHandler).Methods("GET")
	api.HandleFunc("/wallet/generate-seed", handlers.GenerateSeedHandler).Methods("POST")
	api.HandleFunc("/wallet/decode-seed", handlers.DecodeSeedHandler).Methods("POST")
	api.HandleFunc("/wallet/seed-words", handlers.SeedWordsHandler).Methods("GET")
	api.HandleFunc("/wallet/create", handlers.CreateWalletHandler).Methods("POST")
	api.Handle("/wallet/open",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.OpenWalletHandler))).Methods("POST")
	api.HandleFunc("/wallet/status", handlers.GetWalletStatusHandler).Methods("GET")
	api.HandleFunc("/wallet/dashboard", handlers.GetWalletDashboardHandler).Methods("GET")
	api.HandleFunc("/wallet/transactions", handlers.ListTransactionsHandler).Methods("GET")
	api.HandleFunc("/wallet/export", handlers.ExportTransactionsHandler).Methods("GET")
	api.Handle("/wallet/importxpub",
		middleware.RateLimit("importxpub", 30*time.Second, 1)(
			http.HandlerFunc(handlers.ImportXpubHandler))).Methods("POST")
	api.Handle("/wallet/import-accounts",
		middleware.RateLimit("importxpub", 30*time.Second, 1)(
			http.HandlerFunc(handlers.ImportAccountsHandler))).Methods("POST")
	api.HandleFunc("/wallet/accounts", handlers.GetAccountsHandler).Methods("GET")
	api.HandleFunc("/wallet/create-account", handlers.CreateAccountHandler).Methods("POST")
	api.HandleFunc("/wallet/rename-account", handlers.RenameAccountHandler).Methods("POST")
	api.HandleFunc("/wallet/claimable-account-names", handlers.ClaimableAccountNamesHandler).Methods("GET")
	api.HandleFunc("/wallet/account-extended-pubkey", handlers.GetAccountExtendedPubKeyHandler).Methods("GET")
	api.HandleFunc("/wallet/privacy/status", handlers.PrivacyStatusHandler).Methods("GET")
	api.Handle("/wallet/privacy/setup",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.PrivacySetupHandler))).Methods("POST")
	api.Handle("/wallet/privacy/start",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.PrivacyStartHandler))).Methods("POST")
	api.HandleFunc("/wallet/privacy/stop", handlers.PrivacyStopHandler).Methods("POST")
	api.HandleFunc("/wallet/privacy/events", handlers.StreamMixerEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/privacy/mixpool", handlers.MixpoolHandler).Methods("GET")
	api.HandleFunc("/wallet/privacy/mixpool/history", handlers.MixpoolHistoryHandler).Methods("GET")
	api.HandleFunc("/wallet/mixer/debug", handlers.MixerDebugHandler).Methods("GET", "POST")
	api.HandleFunc("/wallet/staking/vsps", handlers.ListVSPsHandler).Methods("GET")
	api.HandleFunc("/wallet/staking/vsp-info", handlers.VSPInfoHandler).Methods("GET")
	api.Handle("/wallet/staking/purchase",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.PurchaseTicketsHandler))).Methods("POST")
	api.HandleFunc("/wallet/staking/purchase/status", handlers.PurchaseStatusHandler).Methods("GET")
	api.HandleFunc("/wallet/staking/purchase/events", handlers.StreamPurchaseEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/staking/tickets", handlers.ListTicketsHandler).Methods("GET")
	api.Handle("/wallet/staking/sync-failed-vsp-tickets",
		middleware.VSPSync.Middleware()(
			http.HandlerFunc(handlers.SyncFailedVSPTicketsHandler))).Methods("POST")
	api.Handle("/wallet/staking/process-unmanaged-vsp-tickets",
		middleware.VSPUnmanaged.Middleware()(
			http.HandlerFunc(handlers.ProcessUnmanagedVSPTicketsHandler))).Methods("POST")
	api.HandleFunc("/wallet/staking/autobuyer/status", handlers.AutobuyerStatusHandler).Methods("GET")
	api.HandleFunc("/wallet/staking/autobuyer/settings", handlers.GetAutobuyerSettingsHandler).Methods("GET")
	api.HandleFunc("/wallet/staking/autobuyer/settings", handlers.SaveAutobuyerSettingsHandler).Methods("POST")
	api.Handle("/wallet/staking/autobuyer/start",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.StartAutobuyerHandler))).Methods("POST")
	api.HandleFunc("/wallet/staking/autobuyer/stop", handlers.StopAutobuyerHandler).Methods("POST")
	api.HandleFunc("/wallet/staking/autobuyer/events", handlers.StreamAutobuyerEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/settings", handlers.GetSettingsHandler).Methods("GET")
	api.HandleFunc("/wallet/settings", handlers.SaveSettingsHandler).Methods("POST")
	api.Handle("/wallet/settings/change-passphrase",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.ChangePassphraseHandler))).Methods("POST")
	api.Handle("/wallet/settings/discover-addresses",
		middleware.RateLimit("discover-addresses", 30*time.Second, 1)(
			http.HandlerFunc(handlers.DiscoverAddressesHandler))).Methods("POST")
	api.HandleFunc("/wallet/settings/logs", handlers.GetLogsHandler).Methods("GET")
	api.HandleFunc("/themes", handlers.GetThemesHandler).Methods("GET")
	api.HandleFunc("/themes", handlers.SaveThemesHandler).Methods("POST")
	api.HandleFunc("/alerts", handlers.ListAlertsHandler).Methods("GET")
	api.HandleFunc("/alerts/summary", handlers.AlertsSummaryHandler).Methods("GET")
	api.HandleFunc("/alerts/read-all", handlers.MarkAllAlertsReadHandler).Methods("POST")
	api.HandleFunc("/alerts/settings", handlers.GetAlertsSettingsHandler).Methods("GET")
	api.HandleFunc("/alerts/settings", handlers.SaveAlertsSettingsHandler).Methods("POST")
	api.HandleFunc("/alerts/{id}/read", handlers.MarkAlertReadHandler).Methods("POST")
	api.Handle("/settings/mcp", auth.RequireAppPassword(http.HandlerFunc(handlers.MCPSettingsHandler))).Methods("GET")
	api.Handle("/settings/mcp/enable", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPEnabledHandler))).Methods("POST")
	api.Handle("/settings/mcp/tls", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPTLSHandler))).Methods("POST")
	api.Handle("/settings/mcp/tokens", auth.RequireAppPassword(http.HandlerFunc(handlers.CreateMCPTokenHandler))).Methods("POST")
	api.Handle("/settings/mcp/tokens/{id}", auth.RequireAppPassword(http.HandlerFunc(handlers.RevokeMCPTokenHandler))).Methods("DELETE")
	api.Handle("/settings/mcp/agents/{id}/domains", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPAgentDomainsHandler))).Methods("POST")
	api.Handle("/settings/mcp/agents/{id}/ips", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPAgentAllowedIPsHandler))).Methods("POST")
	api.Handle("/settings/mcp/agents/{id}/grant", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPGrantHandler))).Methods("POST")
	api.Handle("/settings/mcp/agents/{id}/grant", auth.RequireAppPassword(http.HandlerFunc(handlers.RevokeMCPGrantHandler))).Methods("DELETE")
	api.Handle("/settings/mcp/agents/{id}/unblock", auth.RequireAppPassword(http.HandlerFunc(handlers.UnblockMCPAgentHandler))).Methods("POST")
	api.Handle("/settings/mcp/freeze-all", auth.RequireAppPassword(http.HandlerFunc(handlers.FreezeAllMCPAgentsHandler))).Methods("POST")
	api.Handle("/settings/mcp/audit/export", auth.RequireAppPassword(http.HandlerFunc(handlers.ExportMCPAuditHandler))).Methods("GET")
	api.Handle("/settings/mcp/notify", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPNotifyHandler))).Methods("POST")
	api.Handle("/settings/mcp/logging", auth.RequireAppPassword(http.HandlerFunc(handlers.SetMCPLoggingHandler))).Methods("POST")
	api.HandleFunc("/timestamp/records", handlers.ListTimestampsHandler).Methods("GET")
	api.HandleFunc("/timestamp/records", handlers.CreateTimestampHandler).Methods("POST")
	api.HandleFunc("/timestamp/records/{digest}", handlers.GetTimestampHandler).Methods("GET")
	api.HandleFunc("/timestamp/records/{digest}", handlers.UpdateTimestampHandler).Methods("PATCH")
	api.HandleFunc("/timestamp/records/{digest}", handlers.DeleteTimestampHandler).Methods("DELETE")
	api.HandleFunc("/timestamp/records/{digest}/retry", handlers.RetryTimestampHandler).Methods("POST")
	api.HandleFunc("/timestamp/records/{digest}/proof", handlers.TimestampProofHandler).Methods("GET")
	api.HandleFunc("/timestamp/verify", handlers.VerifyTimestampHandler).Methods("POST")
	api.HandleFunc("/timestamp/validate", handlers.ValidateTimestampHandler).Methods("POST")
	api.Handle("/timestamp/refresh",
		middleware.TimestampRefresh.Middleware()(
			http.HandlerFunc(handlers.RefreshTimestampsHandler))).Methods("POST")
	api.HandleFunc("/timestamp/status", handlers.TimestampStatusHandler).Methods("GET")
	api.HandleFunc("/timestamp/export", handlers.ExportTimestampsHandler).Methods("GET")
	api.HandleFunc("/tor", handlers.GetTorHandler).Methods("GET")
	api.HandleFunc("/tor", handlers.SetTorHandler).Methods("POST")
	api.HandleFunc("/tor/status", handlers.GetTorStatusHandler).Methods("GET")
	api.HandleFunc("/tor/control", handlers.GetTorControlHandler).Methods("GET")
	api.HandleFunc("/tor/newidentity", handlers.TorNewIdentityHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/agendas", handlers.GetAgendasHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/agendas/{id}/votes", handlers.GetAgendaVotesHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/agendas/set", handlers.SetAgendaChoiceHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/treasury/keys", handlers.GetTreasuryKeyPoliciesHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/treasury/keys/set", handlers.SetTreasuryKeyPolicyHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/treasury/tspends", handlers.GetTSpendPoliciesHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/treasury/tspends/set", handlers.SetTSpendPolicyHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/proposals", handlers.GetProposalsHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/proposals/{token}", handlers.GetProposalDetailHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/proposals/cast-vote", handlers.CastPoliteiaVoteHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/proposals/refresh", handlers.RefreshProposalsHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/proposals/load-more", handlers.LoadMoreProposalsHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/archive", handlers.GetPoliteiaArchiveHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/archive/export", handlers.ExportPoliteiaArchiveHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/archive/import", handlers.ImportPoliteiaArchiveHandler).Methods("POST")
	api.Handle("/wallet/governance/votetrickle/start",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.StartVoteTrickleHandler))).Methods("POST")
	api.HandleFunc("/wallet/governance/votetrickle/stop", handlers.StopVoteTrickleHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/votetrickle/status", handlers.VoteTrickleStatusHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/votetrickle/events", handlers.StreamVoteTrickleEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/proposals/{token}/refresh", handlers.RefreshProposalDetailHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/proposals/{token}/vote-eligibility", handlers.PrepareProposalVoteHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/proposals/{token}/verify-votes", handlers.StartProposalVoteCheckHandler).Methods("POST")
	api.HandleFunc("/wallet/governance/proposals/{token}/verify-votes", handlers.ProposalVoteCheckProgressHandler).Methods("GET")
	api.HandleFunc("/wallet/governance/proposals/{token}/votes", handlers.ProposalVotesHandler).Methods("GET")
	api.HandleFunc("/br/version", handlers.BisonrelayVersionHandler).Methods("GET")
	api.HandleFunc("/br/status", handlers.BisonrelayStatusHandler).Methods("GET")
	api.Handle("/br/setup",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.BisonrelaySetupHandler))).Methods("POST")
	api.HandleFunc("/br/backup", handlers.BisonrelayBackupHandler).Methods("GET")
	api.HandleFunc("/br/backup/prepare", handlers.BisonrelayBackupPrepareHandler).Methods("POST")
	api.HandleFunc("/br/backup/status", handlers.BisonrelayBackupStatusHandler).Methods("GET")
	api.HandleFunc("/br/backup/restore", handlers.BisonrelayRestoreBackupHandler).Methods("POST")
	api.HandleFunc("/br/identity", handlers.BisonrelayIdentityHandler).Methods("GET")
	api.HandleFunc("/br/avatar", handlers.BisonrelaySetAvatarHandler).Methods("POST")
	api.HandleFunc("/br/messages", handlers.BisonrelayMessagesHandler).Methods("GET")
	api.HandleFunc("/br/messages/clear", handlers.BisonrelayClearHistoryHandler).Methods("POST")
	api.HandleFunc("/br/unread", handlers.BisonrelayUnreadHandler).Methods("GET")
	api.HandleFunc("/br/unread/mark-read", handlers.BisonrelayMarkReadHandler).Methods("POST")
	api.HandleFunc("/br/contacts", handlers.BisonrelayContactsHandler).Methods("GET")
	api.HandleFunc("/br/contacts/rename", handlers.BisonrelayContactRenameHandler).Methods("POST")
	api.HandleFunc("/br/contacts/kx-reset", handlers.BisonrelayContactKXResetHandler).Methods("POST")
	api.HandleFunc("/br/contacts/reset-all", handlers.BisonrelayContactResetAllHandler).Methods("POST")
	api.HandleFunc("/br/connection", handlers.BisonrelayConnectionHandler).Methods("GET", "POST")
	api.HandleFunc("/br/settings/behavior", handlers.BisonrelayBehaviorSettingsHandler).Methods("GET", "POST")
	api.HandleFunc("/br/notifications/recent", handlers.BisonrelayRecentNotificationsHandler).Methods("GET")
	api.HandleFunc("/br/notifications/delete", handlers.BisonrelayDeleteNotificationHandler).Methods("POST")
	api.HandleFunc("/br/notifications/clear", handlers.BisonrelayClearNotificationsHandler).Methods("POST")
	api.HandleFunc("/br/payments/tips", handlers.BisonrelayTipAttemptsHandler).Methods("GET")
	api.HandleFunc("/br/payments/tips/running", handlers.BisonrelayRunningTipsHandler).Methods("GET")
	api.HandleFunc("/br/filters", handlers.BisonrelayFiltersHandler).Methods("GET", "POST")
	api.HandleFunc("/br/filters/delete", handlers.BisonrelayFilterDeleteHandler).Methods("POST")
	api.HandleFunc("/br/posts/subscribe-all", handlers.BisonrelaySubscribeAllPostsHandler).Methods("POST")
	api.HandleFunc("/br/kx/list", handlers.BisonrelayKXListHandler).Methods("GET")
	api.HandleFunc("/br/kx/searches", handlers.BisonrelayKXSearchesHandler).Methods("GET")
	api.HandleFunc("/br/kx/mediateids", handlers.BisonrelayMediateIDsHandler).Methods("GET", "POST")
	api.HandleFunc("/br/contacts/block", handlers.BisonrelayContactBlockHandler).Methods("POST")
	api.HandleFunc("/br/contacts/blocked", handlers.BisonrelayBlockedContactsHandler).Methods("GET")
	api.HandleFunc("/br/contacts/unblock", handlers.BisonrelayContactUnblockHandler).Methods("POST")
	api.HandleFunc("/br/contacts/ignore", handlers.BisonrelayContactIgnoreHandler).Methods("POST")
	api.HandleFunc("/br/contacts/handshake", handlers.BisonrelayContactHandshakeHandler).Methods("POST")
	api.HandleFunc("/br/contacts/suggest-kx", handlers.BisonrelayContactSuggestKXHandler).Methods("POST")
	api.HandleFunc("/br/contacts/trans-reset", handlers.BisonrelayContactTransResetHandler).Methods("POST")
	api.HandleFunc("/br/contacts/accept-suggestion", handlers.BisonrelayContactAcceptSuggestionHandler).Methods("POST")
	api.HandleFunc("/br/contacts/tip", handlers.BisonrelayContactTipHandler).Methods("POST")
	api.HandleFunc("/br/contacts/subscribe-posts", handlers.BisonrelayContactSubscribePostsHandler).Methods("POST")
	api.HandleFunc("/br/contacts/unsubscribe-posts", handlers.BisonrelayContactUnsubscribePostsHandler).Methods("POST")
	api.HandleFunc("/br/contacts/list-posts", handlers.BisonrelayContactListPostsHandler).Methods("POST")
	api.HandleFunc("/br/contacts/list-content", handlers.BisonrelayContactListContentHandler).Methods("POST")
	api.HandleFunc("/br/contacts/fetch-post", handlers.BisonrelayContactFetchPostHandler).Methods("POST")
	api.HandleFunc("/br/posts", handlers.BisonrelayPostsFeedHandler).Methods("GET")
	api.HandleFunc("/br/posts/body", handlers.BisonrelayPostBodyHandler).Methods("GET")
	api.HandleFunc("/br/posts/embed-data", handlers.BisonrelayPostsEmbedDataHandler).Methods("GET")
	api.HandleFunc("/br/posts/comments", handlers.BisonrelayPostCommentsHandler).Methods("GET")
	api.HandleFunc("/br/posts/comment", handlers.BisonrelayPostCommentHandler).Methods("POST")
	api.HandleFunc("/br/posts/hearts", handlers.BisonrelayPostHeartsHandler).Methods("GET")
	api.HandleFunc("/br/posts/heart", handlers.BisonrelayPostHeartHandler).Methods("POST")
	api.HandleFunc("/br/posts/receivereceipts", handlers.BisonrelayPostReceiveReceiptsHandler).Methods("GET")
	api.HandleFunc("/br/posts/comment-receivereceipts", handlers.BisonrelayPostCommentReceiptsHandler).Methods("GET")
	api.HandleFunc("/br/posts/relay", handlers.BisonrelayPostRelayHandler).Methods("POST")
	api.HandleFunc("/br/posts/new", handlers.BisonrelayPostsNewHandler).Methods("POST")
	api.HandleFunc("/br/posts/render", handlers.BisonrelayPostsRenderHandler).Methods("POST")
	api.HandleFunc("/br/pages/render", handlers.BisonrelayPagesRenderHandler).Methods("POST")
	api.HandleFunc("/br/pages/check", handlers.BisonrelayPagesCheckHandler).Methods("POST")
	api.HandleFunc("/br/shared-files", handlers.BisonrelaySharedFilesHandler).Methods("GET")
	api.HandleFunc("/br/embeds/{contact}/{filename}", handlers.BisonrelayEmbedHandler).Methods("GET")
	api.HandleFunc("/br/downloads/{contact}", handlers.BisonrelayDownloadsListHandler).Methods("GET")
	api.HandleFunc("/br/downloads/{contact}/{filename}", handlers.BisonrelayDownloadHandler).Methods("GET")
	api.HandleFunc("/br/files/send", handlers.BisonrelayFileSendHandler).Methods("POST")
	api.HandleFunc("/br/files/add", handlers.BisonrelayManageAddHandler).Methods("POST")
	api.HandleFunc("/br/files/shared/remove", handlers.BisonrelayManageUnshareHandler).Methods("POST")
	api.HandleFunc("/br/files/downloads", handlers.BisonrelayManageDownloadsHandler).Methods("GET")
	api.HandleFunc("/br/files/downloads/cancel", handlers.BisonrelayManageCancelDownloadHandler).Methods("POST")
	api.HandleFunc("/br/files/downloads/delete", handlers.BisonrelayManageDeleteDownloadHandler).Methods("POST")
	api.HandleFunc("/br/content/get", handlers.BisonrelayContentGetHandler).Methods("POST")
	api.HandleFunc("/br/content/file", handlers.BisonrelayContentFileHandler).Methods("GET")
	api.HandleFunc("/br/rates", handlers.BisonrelayRatesHandler).Methods("GET")
	api.HandleFunc("/br/store/mode", handlers.BisonrelayStoreModeHandler).Methods("GET", "POST")
	api.HandleFunc("/br/store/products", handlers.BisonrelayStoreProductsHandler).Methods("GET", "POST")
	api.HandleFunc("/br/store/products/delete", handlers.BisonrelayStoreProductDeleteHandler).Methods("POST")
	api.HandleFunc("/br/store/orders", handlers.BisonrelayStoreOrdersHandler).Methods("GET")
	api.HandleFunc("/br/store/orders/status", handlers.BisonrelayStoreOrderStatusHandler).Methods("POST")
	api.HandleFunc("/br/store/orders/comment", handlers.BisonrelayStoreOrderCommentHandler).Methods("POST")
	api.HandleFunc("/br/store/files/upload", handlers.BisonrelayStoreFileUploadHandler).Methods("POST")
	api.HandleFunc("/br/store/files/list", handlers.BisonrelayStoreFilesListHandler).Methods("GET")
	api.HandleFunc("/br/store/files/get", handlers.BisonrelayStoreFileGetHandler).Methods("GET")
	api.HandleFunc("/br/store/files/delete", handlers.BisonrelayStoreFileDeleteHandler).Methods("POST")
	api.HandleFunc("/br/store/templates", handlers.BisonrelayStoreTemplatesHandler).Methods("GET")
	api.HandleFunc("/br/store/templates/file", handlers.BisonrelayStoreTemplateFileHandler).Methods("GET")
	api.HandleFunc("/br/store/templates/save", handlers.BisonrelayStoreTemplateSaveHandler).Methods("POST")
	api.HandleFunc("/br/store/templates/delete", handlers.BisonrelayStoreTemplateDeleteHandler).Methods("POST")
	api.HandleFunc("/br/pages/fetch", handlers.BisonrelayPagesFetchHandler).Methods("POST")
	api.HandleFunc("/br/pages/local", handlers.BisonrelayPagesLocalListHandler).Methods("GET")
	api.HandleFunc("/br/pages/local/file", handlers.BisonrelayPagesLocalFileHandler).Methods("GET")
	api.HandleFunc("/br/pages/local/save", handlers.BisonrelayPagesLocalSaveHandler).Methods("POST")
	api.HandleFunc("/br/pages/local/delete", handlers.BisonrelayPagesLocalDeleteHandler).Methods("POST")
	api.HandleFunc("/br/contacts/groups", handlers.BisonrelayContactGroupsHandler).Methods("GET", "POST")
	api.HandleFunc("/br/contacts/groups/assign", handlers.BisonrelayContactGroupAssignHandler).Methods("POST")
	api.HandleFunc("/br/contacts/groups/settings", handlers.BisonrelayContactGroupSettingsHandler).Methods("POST")
	api.HandleFunc("/br/stats/overview", handlers.BisonrelayStatsOverviewHandler).Methods("GET")
	api.HandleFunc("/br/stats/payments", handlers.BisonrelayStatsPaymentsHandler).Methods("GET")
	api.HandleFunc("/br/stats/payments/clear", handlers.BisonrelayClearPayStatsHandler).Methods("POST")
	api.HandleFunc("/br/stats/network", handlers.BisonrelayStatsNetworkHandler).Methods("GET")
	api.HandleFunc("/br/stats/contacts", handlers.BisonrelayStatsContactsHandler).Methods("GET")
	api.HandleFunc("/br/stats/posts", handlers.BisonrelayStatsPostsHandler).Methods("GET")
	api.HandleFunc("/br/rtdt/invites", handlers.BisonrelayRTDTInvitesHandler).Methods("GET")
	api.HandleFunc("/br/rtdt/sessions", handlers.BisonrelayRTDTListHandler).Methods("GET")
	api.HandleFunc("/br/rtdt/sessions/create", handlers.BisonrelayRTDTCreateHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/create-instant", handlers.BisonrelayRTDTCreateInstantHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/invite", handlers.BisonrelayRTDTInviteHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/accept", handlers.BisonrelayRTDTAcceptHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/decline", handlers.BisonrelayRTDTDeclineHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/join", handlers.BisonrelayRTDTJoinHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/leave", handlers.BisonrelayRTDTLeaveHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/dissolve", handlers.BisonrelayRTDTDissolveHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/kick", handlers.BisonrelayRTDTKickHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/remove", handlers.BisonrelayRTDTRemoveHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/rotate-cookies", handlers.BisonrelayRTDTRotateCookiesHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/messages", handlers.BisonrelayRTDTMessagesHandler).Methods("GET")
	api.HandleFunc("/br/rtdt/sessions/{rv}/chat", handlers.BisonrelayRTDTChatHandler).Methods("POST")
	api.HandleFunc("/br/rtdt/sessions/{rv}/audio", handlers.BisonrelayRTDTAudioHandler).Methods("GET")
	api.HandleFunc("/br/gc", handlers.BisonrelayGCListHandler).Methods("GET")
	api.HandleFunc("/br/gc/create", handlers.BisonrelayGCCreateHandler).Methods("POST")
	api.HandleFunc("/br/gc/invites", handlers.BisonrelayGCInvitesListHandler).Methods("GET")
	api.HandleFunc("/br/gc/invites/accept", handlers.BisonrelayGCInvitesAcceptHandler).Methods("POST")
	api.HandleFunc("/br/gc/invites/blocked/dismiss", handlers.BisonrelayGCBlockedReinviteDismissHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}", handlers.BisonrelayGCDetailHandler).Methods("GET")
	api.HandleFunc("/br/gc/{gcid}/invite", handlers.BisonrelayGCInviteHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/message", handlers.BisonrelayGCMessageHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/history", handlers.BisonrelayGCHistoryHandler).Methods("GET")
	api.HandleFunc("/br/gc/{gcid}/history/clear", handlers.BisonrelayGCClearHistoryHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/part", handlers.BisonrelayGCPartHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/kill", handlers.BisonrelayGCKillHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/kick", handlers.BisonrelayGCKickHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/block", handlers.BisonrelayGCBlockHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/unblock", handlers.BisonrelayGCUnblockHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/admins", handlers.BisonrelayGCAdminsHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/owner", handlers.BisonrelayGCOwnerHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/upgrade", handlers.BisonrelayGCUpgradeHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/alias", handlers.BisonrelayGCAliasHandler).Methods("POST")
	api.HandleFunc("/br/gc/{gcid}/resend-list", handlers.BisonrelayGCResendListHandler).Methods("POST")
	api.HandleFunc("/br/pm", handlers.BisonrelayPMHandler).Methods("POST")
	api.HandleFunc("/br/audionote", handlers.BisonrelayAudioNoteHandler).Methods("POST")
	api.HandleFunc("/br/invites/write", handlers.BisonrelayInviteWriteHandler).Methods("POST")
	api.HandleFunc("/br/invites/accept", handlers.BisonrelayInviteAcceptHandler).Methods("POST")
	api.HandleFunc("/br/join-decred-pulse", handlers.JoinDecredPulseHandler).Methods("POST")
	api.HandleFunc("/br/join-decred-pulse", handlers.CommunityJoinStatusHandler).Methods("GET")
	api.HandleFunc("/br/join-decred-pulse/accept", handlers.CommunityJoinAcceptHandler).Methods("POST")
	api.HandleFunc("/br/events", handlers.BisonrelayEventsHandler).Methods("GET")
	// BR-MCP client bridge (agent access to Bison Relay tool bots), proxied
	// to brclientd's mcpclient endpoints.
	// The bridge holds a durable bearer token, sets the caps that bound what it
	// pays, and approves real payments, so it is gated like the agent surface's
	// own settings above rather than left on RequireAuth's pass-through.
	api.Handle("/br/mcp/settings", auth.RequireAppPassword(http.HandlerFunc(handlers.BisonrelayMCPSettingsHandler))).Methods("GET", "POST")
	api.Handle("/br/mcp/pending", auth.RequireAppPassword(http.HandlerFunc(handlers.BisonrelayMCPPendingHandler))).Methods("GET")
	api.Handle("/br/mcp/pending/resolve", auth.RequireAppPassword(http.HandlerFunc(handlers.BisonrelayMCPResolvePendingHandler))).Methods("POST")
	api.Handle("/br/mcp/spend", auth.RequireAppPassword(http.HandlerFunc(handlers.BisonrelayMCPSpendHandler))).Methods("GET")
	api.HandleFunc("/wallet/ln/status", handlers.LightningStatusHandler).Methods("GET")
	api.Handle("/wallet/ln/setup",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.LightningSetupHandler))).Methods("POST")
	api.Handle("/wallet/ln/unlock",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.LightningUnlockHandler))).Methods("POST")
	api.HandleFunc("/wallet/ln/info", handlers.LightningInfoHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/balance", handlers.LightningBalanceHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/activity", handlers.LightningActivityHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/channels", handlers.LightningChannelsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/channels/open", handlers.LightningOpenChannelHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/channels/close", handlers.LightningCloseChannelHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/peers", handlers.LightningPeersHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/peers/reconnect", handlers.LightningReconnectPeerHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/peer-presets", handlers.LightningPeerPresetsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/liquidity/defaults", handlers.LightningLiquidityDefaultsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/liquidity/estimate", handlers.LightningLiquidityEstimateHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/liquidity/request", handlers.LightningLiquidityRequestHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/liquidity/confirm", handlers.LightningLiquidityConfirmHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/liquidity/confirm/pending", handlers.LightningLiquidityConfirmPendingHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/liquidity/confirm/events", handlers.StreamLiquidityConfirmEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/autopilot", handlers.LightningAutopilotStatusHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/autopilot", handlers.LightningAutopilotSetHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/autopilot/scores", handlers.LightningAutopilotScoresHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/graph/search", handlers.LightningGraphSearchHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/channel-events", handlers.LightningChannelEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/network", handlers.LightningNetworkHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/send/decode", handlers.LightningDecodePayReqHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/send", handlers.LightningSendPaymentHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/payments", handlers.LightningPaymentsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/invoices", handlers.LightningInvoicesHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/invoices/add", handlers.LightningAddInvoiceHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/invoices/cancel", handlers.LightningCancelInvoiceHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/invoice-events", handlers.LightningInvoiceEventsHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/backup", handlers.LightningBackupExportHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/backup/verify", handlers.LightningBackupVerifyHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/watchtowers", handlers.LightningWatchtowersHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/watchtowers/add", handlers.LightningWatchtowerAddHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/watchtowers/remove", handlers.LightningWatchtowerRemoveHandler).Methods("POST")
	api.HandleFunc("/wallet/ln/graph/node", handlers.LightningGraphNodeHandler).Methods("GET")
	api.HandleFunc("/wallet/ln/graph/routes", handlers.LightningGraphRoutesHandler).Methods("POST")
	api.HandleFunc("/wallet/next-address", handlers.NextAddressHandler).Methods("GET")
	api.HandleFunc("/wallet/validate-address", handlers.ValidateAddressHandler).Methods("GET")
	api.HandleFunc("/wallet/chain-mode", handlers.GetChainModeHandler).Methods("GET")
	api.HandleFunc("/wallet/chain-mode", handlers.SetChainModeHandler).Methods("POST")
	api.Handle("/wallet/sign-message",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.SignMessageHandler))).Methods("POST")
	api.HandleFunc("/wallet/verify-message", handlers.VerifyMessageHandler).Methods("POST")
	api.HandleFunc("/wallet/construct-transaction", handlers.ConstructTransactionHandler).Methods("POST")
	api.Handle("/wallet/sign-publish-transaction",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.SignPublishTransactionHandler))).Methods("POST")
	api.HandleFunc("/wallet/decode-signed-transaction", handlers.DecodeSignedTransactionHandler).Methods("POST")
	api.HandleFunc("/wallet/broadcast-signed-transaction", handlers.BroadcastSignedTransactionHandler).Methods("POST")
	api.HandleFunc("/wallet/build-sign-request", handlers.BuildSignRequestHandler).Methods("POST")
	api.HandleFunc("/wallet/device-balance", handlers.DeviceBalanceHandler).Methods("GET")
	api.HandleFunc("/wallet/parse-account-export", handlers.ParseAccountExportHandler).Methods("POST")
	api.HandleFunc("/wallet/signing-device", handlers.SigningDeviceHandler).Methods("POST")
	api.HandleFunc("/wallet/airgap/message-request", handlers.AirgapMessageRequestHandler).Methods("POST")
	api.HandleFunc("/wallet/airgap/message-signature", handlers.AirgapMessageSignatureHandler).Methods("POST")
	api.Handle("/wallet/airgap/scan-frame",
		middleware.RateLimit("airgap-scan", 100*time.Millisecond, 10)(
			http.HandlerFunc(handlers.AirgapScanFrameHandler))).Methods("POST")
	api.Handle("/wallet/airgap/ur-progress",
		middleware.RateLimit("airgap-ur", 100*time.Millisecond, 10)(
			http.HandlerFunc(handlers.AirgapURProgressHandler))).Methods("POST")

	// Shared wallets: multisig coordinated over Bison Relay.
	api.HandleFunc("/msig/wallets", handlers.MsigWalletsHandler).Methods("GET")
	api.Handle("/msig/wallets/invite",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigInviteHandler))).Methods("POST")
	api.Handle("/msig/wallets/accept",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigAcceptHandler))).Methods("POST")
	api.Handle("/msig/wallets/activate",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigActivateHandler))).Methods("POST")
	api.Handle("/msig/wallets/confirm",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigConfirmHandler))).Methods("POST")
	api.HandleFunc("/msig/wallets/decline", handlers.MsigDeclineHandler).Methods("POST")
	api.HandleFunc("/msig/wallets/cancel", handlers.MsigCancelHandler).Methods("POST")
	api.HandleFunc("/msig/wallets/detail", handlers.MsigDetailHandler).Methods("GET")
	api.HandleFunc("/msig/wallets/backup", handlers.MsigBackupHandler).Methods("GET")
	api.HandleFunc("/msig/wallets/history", handlers.MsigHistoryHandler).Methods("GET")
	api.Handle("/msig/wallets/restore",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigRestoreHandler))).Methods("POST")
	api.HandleFunc("/msig/hide", handlers.MsigHideHandler).Methods("POST")
	api.Handle("/msig/proposals/propose",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigProposeHandler))).Methods("POST")
	api.HandleFunc("/msig/proposals/preview", handlers.MsigPreviewHandler).Methods("POST")
	api.Handle("/msig/proposals/sign",
		middleware.Unlock.Middleware()(
			http.HandlerFunc(handlers.MsigSignHandler))).Methods("POST")
	api.HandleFunc("/msig/proposals/reject", handlers.MsigRejectHandler).Methods("POST")
	api.HandleFunc("/msig/proposals/abort", handlers.MsigAbortHandler).Methods("POST")
	api.HandleFunc("/msig/proposals/rebroadcast", handlers.MsigRebroadcastHandler).Methods("POST")
	api.HandleFunc("/msig/pending", handlers.MsigPendingHandler).Methods("GET")
	api.HandleFunc("/msig/refresh", handlers.MsigRefreshHandler).Methods("POST")
	api.HandleFunc("/msig/receive", handlers.MsigReceiveHandler).Methods("POST")
	api.HandleFunc("/msig/outbox", handlers.MsigManualOutboxHandler).Methods("GET")
	api.HandleFunc("/msig/outbox/done", handlers.MsigManualDoneHandler).Methods("POST")
	api.HandleFunc("/msig/import", handlers.MsigImportHandler).Methods("POST")
	api.Handle("/wallet/rescan",
		middleware.RateLimit("rescan", 60*time.Second, 1)(
			http.HandlerFunc(handlers.RescanWalletHandler))).Methods("POST")
	api.HandleFunc("/wallet/sync-progress", handlers.GetSyncProgressHandler).Methods("GET")

	// WebSocket streaming routes (log-based monitoring, does not start rescans)
	api.HandleFunc("/wallet/grpc/stream-rescan", handlers.StreamRescanGrpcHandler).Methods("GET")

	// Explorer routes
	api.HandleFunc("/explorer/search", handlers.SearchHandler).Methods("GET")
	api.HandleFunc("/explorer/blocks/recent", handlers.GetRecentBlocksHandler).Methods("GET")
	api.HandleFunc("/explorer/blocks/{height:[0-9]+}", handlers.GetBlockByHeightHandler).Methods("GET")
	api.HandleFunc("/explorer/blocks/hash/{hash}", handlers.GetBlockByHashHandler).Methods("GET")
	api.HandleFunc("/explorer/transactions/{txhash}", handlers.GetTransactionHandler).Methods("GET")
	api.HandleFunc("/explorer/address/{address}", handlers.GetAddressHandler).Methods("GET")
	api.HandleFunc("/explorer/mempool", handlers.GetMempoolTransactionsHandler).Methods("GET")

	// Treasury/Governance routes
	api.HandleFunc("/treasury/info", handlers.GetTreasuryInfoHandler).Methods("GET")
	api.HandleFunc("/treasury/balance-history", handlers.GetTreasuryBalanceHistoryHandler).Methods("GET")
	api.HandleFunc("/treasury/spend-limit", handlers.GetTreasurySpendLimitHandler).Methods("GET")
	api.HandleFunc("/treasury/outlook", handlers.GetTreasuryOutlookHandler).Methods("GET")
	api.HandleFunc("/treasury/runway", handlers.GetTreasuryRunwayHandler).Methods("GET")
	api.HandleFunc("/treasury/scan-history", handlers.TriggerTSpendScanHandler).Methods("POST")
	api.HandleFunc("/treasury/scan-progress", handlers.GetTSpendScanProgressHandler).Methods("GET")
	api.HandleFunc("/treasury/scan-results", handlers.GetTSpendScanResultsHandler).Methods("GET")

	// Serve embedded static files for frontend
	distFS, err := fs.Sub(embeddedFiles, "web/dist")
	if err != nil {
		dcrpLog.Warnf("Could not load embedded frontend files: %v", err)
		dcrpLog.Warn("Frontend will not be available. This is expected in development mode.")
	} else {
		// Allow the inline scripts shipped in index.html (the pre-mount theme
		// loader) under the strict script-src 'self' CSP by hashing them at
		// startup. Recomputing from the embedded HTML means edits to the inline
		// script never require updating the CSP by hand.
		if html, rerr := fs.ReadFile(distFS, "index.html"); rerr == nil {
			var hashes []string
			for _, m := range inlineScriptRe.FindAllSubmatch(html, -1) {
				hashes = append(hashes, middleware.InlineScriptHash(m[1]))
			}
			middleware.ConfigureInlineScriptHashes(hashes...)
		} else {
			dcrpLog.Warnf("Could not hash inline frontend scripts for CSP: %v", rerr)
		}

		staticSrv := newStaticServer(distFS)

		// Serve static files with SPA fallback
		r.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			path := req.URL.Path

			// Skip API routes
			if strings.HasPrefix(path, "/api") {
				http.NotFound(w, req)
				return
			}

			// Try to serve the requested file
			if path != "/" {
				filePath := strings.TrimPrefix(path, "/")
				if _, err := distFS.Open(filePath); err == nil {
					// The dcrtime file-hashing Web Worker is the only place
					// WebAssembly runs; grant it (and nothing else) the
					// wasm-unsafe-eval CSP token. The strict document CSP set by
					// SecurityHeaders is left untouched for every other asset.
					if strings.Contains(filePath, "dcrtime-hash-worker") {
						w.Header().Set("Content-Security-Policy",
							"default-src 'none'; script-src 'self' 'wasm-unsafe-eval'")
					}
					staticSrv.ServeHTTP(w, req)
					return
				}
			}

			// A miss under assets/ is a stale or mistyped hashed URL, never
			// an SPA route; the fallback would answer it with HTML.
			if strings.HasPrefix(path, "/assets/") {
				http.NotFound(w, req)
				return
			}

			// Fallback to index.html for SPA routing
			req.URL.Path = "/"
			staticSrv.ServeHTTP(w, req)
		})
	}

	// Start server
	port := getEnv("PORT", "8080")
	address := fmt.Sprintf(":%s", port)

	dcrpLog.Infof("Starting dcrpulse Dashboard server on %s", address)
	dcrpLog.Info("Node endpoints: /api/dashboard, /api/node/*, /api/blockchain/*, /api/network/*")
	dcrpLog.Info("Wallet endpoints: /api/wallet/status, /api/wallet/dashboard, /api/wallet/importxpub")
	dcrpLog.Info("Wallet gRPC endpoints: /api/wallet/grpc/stream-rescan (real-time streaming)")
	dcrpLog.Info("Explorer endpoints: /api/explorer/search, /api/explorer/blocks/*, /api/explorer/transactions/*")
	dcrpLog.Info("Treasury endpoints: /api/treasury/info, /api/treasury/scan-history, /api/treasury/scan-progress")
	dcrpLog.Info("Frontend: Embedded static files served at /")
	if strings.TrimSpace(os.Getenv("DASHBOARD_ALLOWED_HOSTS")) == "*" {
		dcrpLog.Warn("DASHBOARD_ALLOWED_HOSTS=* accepts any Host header")
	}
	// The listener always binds every interface inside the container; which
	// interface the port reaches on the host is Docker's decision, so compose
	// hands the value over rather than the process trying to observe it.
	if bind := strings.TrimSpace(os.Getenv("DASHBOARD_HOST_BIND")); isNonLoopbackHostBind(bind) &&
		!auth.Enabled() && !auth.Locked() {
		dcrpLog.Warnf("the dashboard is published on %s with no app password set; "+
			"anyone who can reach this port can use the wallet API", bind)
	}
	// Optional MCP server (disabled unless MCP_ENABLE=true): exposes dcrpulse
	// capabilities to AI agents over streamable HTTP on a separate listener,
	// reusing the in-process daemon clients. Bound to 127.0.0.1 by default.
	// Load the saved agent roster first so the Settings -> Agents panel can
	// manage tokens even while the listener is disabled.
	if err := mcp.LoadPersisted(); err != nil {
		dcrlog.MCPS.Warnf("load saved agents: %v", err)
	}
	mcp.Start(mcp.ConfigFromEnv())

	// The host check wraps the router rather than joining r.Use: mux only runs
	// root middleware on a matched route, and a dev build without the embedded
	// frontend has no catch-all to match.
	srv := newDashboardServer(address, middleware.RequireAllowedHost(r))
	srv.RegisterOnShutdown(handlers.CloseWebSockets)

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	serveErr := make(chan error, 1)
	go func() {
		ln, err := listenDashboard(address)
		if err != nil {
			serveErr <- err
			return
		}
		serveErr <- srv.Serve(ln)
	}()
	select {
	case err := <-serveErr:
		dcrpLog.Errorf("HTTP server: %v", err)
		// os.Exit skips deferred calls, so the rotator is closed by hand.
		dcrlog.CloseRotator()
		os.Exit(1)
	case <-sigCtx.Done():
	}
	// Signals stay caught, so a second one cannot cut the relock short.
	shutdown(srv, cancelRoot)
	dcrlog.CloseRotator()
}

// shutdownTimeout keeps the whole stop, the final relock's own 15s included,
// inside the compose stop_grace_period of 90s.
const shutdownTimeout = 70 * time.Second

// shutdown stops the dashboard in the order of Decrediton's finalCloseWallet:
// no new work, open requests and sockets finish, the wallet work it runs stops
// and relocks, and only then the background loops and the wallet sync end.
func shutdown(srv *http.Server, cancelRoot context.CancelFunc) {
	dcrpLog.Info("Shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	services.BeginShutdown()
	mcp.Stop()
	httpDone := make(chan error, 1)
	go func() { httpDone <- srv.Shutdown(ctx) }()
	services.StopWalletWork(ctx)
	if err := <-httpDone; err != nil && !errors.Is(err, http.ErrServerClosed) {
		dcrpLog.Warnf("HTTP server stopped with requests still in flight: %v", err)
	}
	cancelRoot()
	dcrpLog.Info("Shutdown complete")
}

func getEnv(key, defaultValue string) string {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue
	}
	return value
}

// superviseRpcSync keeps an RpcSync stream open whenever the wallet is
// loaded; reconnects with backoff on failure.
func superviseRpcSync(ctx context.Context) {
	firstStart := true
	backoff := 5 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}

		// While a wallet switch tears the daemon down and brings a different
		// wallet up, park here so we neither touch the gRPC clients being
		// reconnected nor race for dcrwallet's single RpcSync slot.
		for services.SyncPaused() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
			}
		}

		// Wait for wallet to be loaded (user must open via UI on a fresh
		// dashboard restart, OR auto-loaded if dcrwallet kept state).
		if !waitForWalletLoaded(ctx) {
			return
		}

		// During a restore, the dedicated account-discovery sync owns
		// dcrwallet's single RpcSync slot (it carries the private passphrase to
		// keep the wallet unlocked for discovery). Opening our passphrase-less
		// sync now would steal that slot, leaving accounts undiscovered and
		// corrupting per-account keys written during restore. Wait it out.
		for services.RestoreDiscoveryActive() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}

		// The sync mode is read per attempt, so a mode change only has to end
		// the running attempt.
		spv := services.SPVActive()
		if firstStart {
			dcrpLog.Infof("Wallet sync resumed on startup (spv=%v)", spv)
			firstStart = false
		} else {
			dcrpLog.Infof("Reconnecting wallet sync (spv=%v)", spv)
		}

		// Run on a per-attempt cancellable context so PauseSync can interrupt
		// the otherwise-blocking sync stream the moment a switch begins.
		attemptCtx, cancelAttempt := context.WithCancel(ctx)
		services.RegisterSyncCancel(cancelAttempt)
		started := time.Now()
		var err error
		if spv {
			err = services.EnsureSpvSync(attemptCtx)
		} else {
			err = services.EnsureRpcSync(attemptCtx)
		}
		// An attempt ended on purpose (a switch or a sync mode change) is not a
		// connection failure.
		endedOnPurpose := attemptCtx.Err() != nil
		cancelAttempt()
		if ctx.Err() != nil {
			return
		}
		backoff = services.NextSupervisorBackoff(backoff, time.Since(started))
		if err != nil && !endedOnPurpose {
			services.MarkSyncDisconnected(err.Error())
			dcrpLog.Warnf("RPC sync error (will retry in %v): %v", backoff, err)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

// superviseDcrdNotify keeps the dcrd block-notification client up while dcrd
// runs and down in SPV mode. The client dials with retry, but it cannot be built
// at all until dcrd has written its RPC cert, so creating it is retried here.
func superviseDcrdNotify(ctx context.Context, cfg rpc.Config) {
	for {
		switch {
		case services.DcrdOff():
			rpc.ShutdownDcrdNotifyClient()
		case !rpc.DcrdNotifyClientUp():
			if err := rpc.InitDcrdNotifyClient(cfg, services.TriggerNodeSyncRefresh); err != nil {
				dcrpLog.Warnf("dcrd notification client unavailable (progress falls back to timer): %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

func waitForWalletLoaded(ctx context.Context) bool {
	for {
		// Don't touch the gRPC clients while a switch is reconnecting them.
		if services.SyncPaused() {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(1 * time.Second):
			}
			continue
		}
		loadCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		loaded, _ := services.CheckWalletLoaded(loadCtx)
		cancel()
		if loaded {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}

// isNonLoopbackHostBind reports whether any comma-separated bind address in
// DASHBOARD_HOST_BIND exposes the dashboard outside loopback.
func isNonLoopbackHostBind(bind string) bool {
	for _, raw := range strings.Split(bind, ",") {
		h := strings.TrimSpace(raw)
		if h == "" {
			continue
		}
		if h == "127.0.0.1" || strings.EqualFold(h, "localhost") || h == "::1" || h == "[::1]" {
			continue
		}
		if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil && ip.IsLoopback() {
			continue
		}
		return true
	}
	return false
}
