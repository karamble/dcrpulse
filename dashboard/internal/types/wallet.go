// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package types

import "time"

// WalletDashboardData represents all wallet dashboard metrics
type WalletDashboardData struct {
	WalletStatus WalletStatus       `json:"walletStatus"`
	AccountInfo  AccountInfo        `json:"accountInfo"`
	Accounts     []AccountInfo      `json:"accounts"`
	StakingInfo  *WalletStakingInfo `json:"stakingInfo,omitempty"`
	LastUpdate   time.Time          `json:"lastUpdate"`
}

type WalletStatus struct {
	Status           string  `json:"status"` // "locked", "unlocked", "syncing", "synced", "no_wallet", "disconnected"
	SyncProgress     float64 `json:"syncProgress"`
	SyncHeight       int64   `json:"syncHeight"`
	BestBlockHash    string  `json:"bestBlockHash"`
	Version          string  `json:"version"`
	Unlocked         bool    `json:"unlocked"`
	DaemonConnected  bool    `json:"daemonConnected"`
	RescanInProgress bool    `json:"rescanInProgress"`
	SyncMessage      string  `json:"syncMessage"`
	IsWatchOnly      bool    `json:"isWatchOnly"` // dcrwallet reports the wallet is watching-only (no spending keys)
	// SigningDevice names the air-gapped device a watch-only wallet signs with.
	SigningDevice string `json:"signingDevice,omitempty"`
}

type AccountInfo struct {
	AccountName             string  `json:"accountName"`
	TotalBalance            float64 `json:"totalBalance"`
	SpendableBalance        float64 `json:"spendableBalance"`
	ImmatureBalance         float64 `json:"immatureBalance"`
	UnconfirmedBalance      float64 `json:"unconfirmedBalance"`
	LockedByTickets         float64 `json:"lockedByTickets"`
	VotingAuthority         float64 `json:"votingAuthority"`
	ImmatureCoinbaseRewards float64 `json:"immatureCoinbaseRewards"`
	ImmatureStakeGeneration float64 `json:"immatureStakeGeneration"`
	AccountNumber           uint32  `json:"accountNumber"`
	AccountEncrypted        bool    `json:"accountEncrypted"`
	AccountUnlocked         bool    `json:"accountUnlocked"`
	// SharedWallet marks a shared wallet's dedicated key account; spend
	// selectors hide it because it never holds direct funds.
	SharedWallet bool `json:"sharedWallet,omitempty"`
	// Reserved marks accounts other daemons bind to by name (mixed/unmixed/
	// lightning/dex) or the imported bucket; the UI hides their rename action.
	Reserved bool `json:"reserved"`
	// Bip44Index is the real BIP44 account index for an imported xpub account
	// (AccountNumber >= 2^31), recorded at import. Nil/omitted for normal accounts,
	// whose AccountNumber already is the BIP44 index. Used to label the account and
	// to drive offline-signing derivation.
	Bip44Index *uint32 `json:"bip44Index,omitempty"`
	// Wallet-wide totals (only populated in primary AccountInfo)
	CumulativeTotal      float64 `json:"cumulativeTotal,omitempty"`
	TotalSpendable       float64 `json:"totalSpendable,omitempty"`
	TotalLockedByTickets float64 `json:"totalLockedByTickets,omitempty"`
}

type Transaction struct {
	TxID                 string     `json:"txid"`
	Amount               float64    `json:"amount"`
	Fee                  float64    `json:"fee,omitempty"`
	Confirmations        int64      `json:"confirmations"`
	BlockHash            string     `json:"blockHash,omitempty"`
	BlockTime            int64      `json:"blockTime,omitempty"`
	Time                 time.Time  `json:"time"`
	Category             string     `json:"category"` // "send", "receive", "immature", "generate"
	TxType               string     `json:"txType"`   // "regular", "ticket", "vote", "revocation"
	Address              string     `json:"address,omitempty"`
	Account              string     `json:"account,omitempty"`
	Vout                 uint32     `json:"vout"`
	Generated            bool       `json:"generated,omitempty"`
	IsMixed              bool       `json:"isMixed,omitempty"`              // CoinJoin/StakeShuffle transaction
	IsVSPFee             bool       `json:"isVSPFee,omitempty"`             // VSP fee payment
	RelatedTicket        string     `json:"relatedTicket,omitempty"`        // Ticket txid for VSP fees
	BlockHeight          int64      `json:"blockHeight,omitempty"`          // Confirmed block height
	IsTicketMature       bool       `json:"isTicketMature,omitempty"`       // Vote: passed 256-block maturity
	BlocksUntilSpendable int64      `json:"blocksUntilSpendable,omitempty"` // Vote: blocks until spendable
	IsChannelFunding     bool       `json:"isChannelFunding,omitempty"`     // LN channel open funding tx
	IsChannelClose       bool       `json:"isChannelClose,omitempty"`       // LN channel close settlement
	DexSwap              *TxDexSwap `json:"dexSwap,omitempty"`              // bisonw trade this tx belongs to
}

// TxDexSwap is what bisonw records about a wallet transaction it made for a
// DEX trade. Values are bisonw's own: atomic amounts and message-rates with
// the conversion factors to render them.
type TxDexSwap struct {
	Role        string       `json:"role"`                 // swap, redeem, refund or funding
	FoldedInto  string       `json:"foldedInto,omitempty"` // funding: the swap tx that carries it
	OrderID     string       `json:"orderId"`
	Host        string       `json:"host"`
	BaseID      uint32       `json:"baseId"`
	QuoteID     uint32       `json:"quoteId"`
	BaseSymbol  string       `json:"baseSymbol"`
	QuoteSymbol string       `json:"quoteSymbol"`
	BaseConv    uint64       `json:"baseConv"`
	QuoteConv   uint64       `json:"quoteConv"`
	Sell        bool         `json:"sell"`
	Matches     []TxDexMatch `json:"matches,omitempty"`
	FundingTxID string       `json:"fundingTxId,omitempty"`
	FundingFee  float64      `json:"fundingFee,omitempty"` // DCR, the folded split's fee
}

// TxDexMatch is one match a swap transaction settles.
type TxDexMatch struct {
	Qty      uint64 `json:"qty"`
	Rate     uint64 `json:"rate"`
	Status   string `json:"status"`
	Active   bool   `json:"active,omitempty"`
	Revoked  bool   `json:"revoked,omitempty"`
	Refunded bool   `json:"refunded,omitempty"`
}

type TransactionListResponse struct {
	Transactions []Transaction `json:"transactions"`
	Total        int           `json:"total"`
}

type ImportXpubRequest struct {
	Xpub        string `json:"xpub"`
	AccountName string `json:"accountName"`
	// AccountIndex is the real BIP44 account index (0,1,2...) the xpub was derived
	// from on the signing device. dcrwallet assigns imported xpub accounts an
	// internal number >= 2^31, so this records the true index for offline signing
	// (the device derives m/44'/coin'/AccountIndex'/branch/index). Optional: nil for
	// a monitor-only xpub with no hardware wallet to spend from; a pointer so an
	// omitted value is distinguishable from a deliberate 0.
	AccountIndex *uint32 `json:"accountIndex,omitempty"`
	Rescan       bool    `json:"rescan"`
}

// ImportAccountsRequest lists accounts to import in one go.
type ImportAccountsRequest struct {
	Accounts []ImportXpubRequest `json:"accounts"`
}

// ImportAccountResult reports one account of an ImportAccountsRequest. Error
// may be set beside Imported when the account is in the wallet but its device
// index was not recorded.
type ImportAccountResult struct {
	AccountName  string  `json:"accountName"`
	AccountIndex *uint32 `json:"accountIndex,omitempty"`
	Imported     bool    `json:"imported"`
	Error        string  `json:"error,omitempty"`
}

// ImportAccountsResponse reports every account of the request, in its order.
type ImportAccountsResponse struct {
	Results  []ImportAccountResult `json:"results"`
	Imported int                   `json:"imported"`
}

type ImportXpubResponse struct {
	Success    bool   `json:"success"`
	Message    string `json:"message"`
	AccountNum uint32 `json:"accountNum,omitempty"`
}

type NextAddressResponse struct {
	Address       string `json:"address"`
	AccountNumber uint32 `json:"accountNumber"`
	// Index is the address's number on the account's receive branch, the
	// "Address #N" a hardware wallet shows. Absent when it is not known.
	Index *uint32 `json:"index,omitempty"`
}

type ValidateAddressResponse struct {
	IsValid       bool   `json:"isValid"`
	IsMine        bool   `json:"isMine"`
	AccountNumber uint32 `json:"accountNumber"`
	IsInternal    bool   `json:"isInternal"`
	Index         uint32 `json:"index"`
}

// SignMessageRequest signs a message with the key behind one of the wallet's
// addresses.
type SignMessageRequest struct {
	Address    string `json:"address"`
	Message    string `json:"message"`
	Passphrase string `json:"passphrase"`
}

type SignMessageResponse struct {
	Signature string `json:"signature"`
}

// VerifyMessageRequest checks a base64 message signature against an address.
type VerifyMessageRequest struct {
	Address   string `json:"address"`
	Message   string `json:"message"`
	Signature string `json:"signature"`
}

type VerifyMessageResponse struct {
	Valid bool `json:"valid"`
}

// TxRecipient is one recipient/amount pair of a transaction. It lets a single
// transaction pay several destinations at once.
type TxRecipient struct {
	Address     string `json:"address"`
	AmountAtoms int64  `json:"amountAtoms"`
}

// ConstructTransactionRequest builds an unsigned transaction. Outputs carries one
// or more recipients; the legacy single Address/AmountAtoms pair is still accepted
// and treated as a one-output Outputs slice. SendAll sweeps the whole spendable
// balance to a single Address (Outputs is ignored).
type ConstructTransactionRequest struct {
	SourceAccount uint32        `json:"sourceAccount"`
	Address       string        `json:"address"`
	AmountAtoms   int64         `json:"amountAtoms"`
	Outputs       []TxRecipient `json:"outputs,omitempty"`
	SendAll       bool          `json:"sendAll"`
}

type ConstructTransactionResponse struct {
	UnsignedTxHex       string `json:"unsignedTxHex"`
	InputsTotalAtoms    int64  `json:"inputsTotalAtoms"`
	OutputsTotalAtoms   int64  `json:"outputsTotalAtoms"`
	ChangeAtoms         int64  `json:"changeAtoms"`
	FeeAtoms            int64  `json:"feeAtoms"`
	TotalDebitedAtoms   int64  `json:"totalDebitedAtoms"`
	EstimatedSignedSize uint32 `json:"estimatedSignedSize"`
}

type SignPublishTransactionRequest struct {
	SourceAccount uint32 `json:"sourceAccount"`
	UnsignedTxHex string `json:"unsignedTxHex"`
	Passphrase    string `json:"passphrase"`
}

type SignPublishTransactionResponse struct {
	TxHash string `json:"txHash"`
}

// DecodeSignedTxRequest carries a signed transaction for preview. SignedTxB64 is
// the base64 of a hardware-wallet file's raw bytes (the Passport ".dcrtx" file is
// the raw serialized transaction); SignedTx is plain-text input (a bare hex string
// scanned UR:DCR-SIGNED-TX parts or an export with "=== ... ===" sections). When
// both are set, SignedTxB64 wins. SignRequestB64 is the sign request the
// transaction answers; when set, the transaction must match it and its
// signatures must verify.
type DecodeSignedTxRequest struct {
	SignedTxB64    string `json:"signedTxB64,omitempty"`
	SignedTx       string `json:"signedTx,omitempty"`
	SignRequestB64 string `json:"signRequestB64,omitempty"`
}

type SignedTxPreviewOutput struct {
	Index       uint32   `json:"index"`
	Address     string   `json:"address,omitempty"`
	Addresses   []string `json:"addresses,omitempty"`
	AmountAtoms int64    `json:"amountAtoms"`
	ScriptClass string   `json:"scriptClass"`
	IsMine      bool     `json:"isMine"`
	IsChange    bool     `json:"isChange"`
}

// SignedTxPreview is the decoded summary shown before broadcasting. FeeKnown is
// false when an input lacks its committed input amount, in which case FeeAtoms is
// not meaningful. TxHex echoes the normalized hex so the broadcast call sends
// exactly what was previewed. RequestChecked is set when the transaction was
// checked against its sign request.
type SignedTxPreview struct {
	Txid              string                  `json:"txid"`
	SizeBytes         int                     `json:"sizeBytes"`
	InputsTotalAtoms  int64                   `json:"inputsTotalAtoms"`
	OutputsTotalAtoms int64                   `json:"outputsTotalAtoms"`
	FeeAtoms          int64                   `json:"feeAtoms"`
	FeeKnown          bool                    `json:"feeKnown"`
	RequestChecked    bool                    `json:"requestChecked"`
	Outputs           []SignedTxPreviewOutput `json:"outputs"`
	TxHex             string                  `json:"txHex"`
}

type BroadcastSignedTxRequest struct {
	SignedTxB64    string `json:"signedTxB64,omitempty"`
	SignedTx       string `json:"signedTx,omitempty"`
	SignRequestB64 string `json:"signRequestB64,omitempty"`
}

type BroadcastSignedTxResponse struct {
	TxHash string `json:"txHash"`
}

// SignRequestExport carries a sign request for an air-gapped hardware wallet:
// the request itself, which is the .dcrtx file of a device that reads files
// and what a signed transaction is checked against, and the request as the UR
// codes the device scans, one part per frame of an animated QR code.
type SignRequestExport struct {
	Device              string   `json:"device"`
	SignRequestB64      string   `json:"signRequestB64"`
	SignRequestParts    []string `json:"signRequestParts"`
	AccountFp           string   `json:"accountFp,omitempty"`
	InputsTotalAtoms    int64    `json:"inputsTotalAtoms"`
	OutputsTotalAtoms   int64    `json:"outputsTotalAtoms"`
	ChangeAtoms         int64    `json:"changeAtoms"`
	FeeAtoms            int64    `json:"feeAtoms"`
	TotalDebitedAtoms   int64    `json:"totalDebitedAtoms"`
	EstimatedSignedSize uint32   `json:"estimatedSignedSize"`
}

// ScanFrameRequest carries one camera frame (JPEG or PNG, base64) to read a
// QR code from; ScanFrameResponse holds its text, empty when none was read.
type ScanFrameRequest struct {
	ImageB64 string `json:"imageB64"`
}

type ScanFrameResponse struct {
	Text string `json:"text"`
}

// URProgressRequest carries the UR codes scanned so far for one resource;
// URProgressResponse tells how far they get and whether they complete it.
type URProgressRequest struct {
	Parts []string `json:"parts"`
}

type URProgressResponse struct {
	Fraction float64 `json:"fraction"`
	Complete bool    `json:"complete"`
}

// AirgapMessageRequestInput asks for a message signing request for an
// air-gapped device.
type AirgapMessageRequestInput struct {
	Address string `json:"address"`
	Message string `json:"message"`
}

// AirgapMessageRequest carries a message signing request as .dcrmsg file
// bytes and as UR codes. RequestB64 and FileName are empty for a device that
// reads no files.
type AirgapMessageRequest struct {
	Device       string   `json:"device"`
	RequestB64   string   `json:"requestB64"`
	RequestParts []string `json:"requestParts"`
	FileName     string   `json:"fileName"`
	AccountFp    string   `json:"accountFp"`
}

// AirgapMessageSignatureInput carries the device's answer (SignatureB64: the
// bytes of its file; SignatureText: its scanned code) with the address and
// message that were sent for signing.
type AirgapMessageSignatureInput struct {
	SignatureB64  string `json:"signatureB64,omitempty"`
	SignatureText string `json:"signatureText,omitempty"`
	Address       string `json:"address"`
	Message       string `json:"message"`
}

// AirgapMessageSignature is a verified signature from the device, in the
// base64 form dcrwallet and dcrd verify.
type AirgapMessageSignature struct {
	Address   string `json:"address"`
	Signature string `json:"signature"`
	AccountFp string `json:"accountFp"`
}

// DeviceBalanceAccount is the balance export of one account: the text an
// air-gapped device reads for its display, as file bytes and as a UR code.
// The device matches it to its account by the fingerprint.
type DeviceBalanceAccount struct {
	Name   string  `json:"name"`
	Number uint32  `json:"number"`
	Fp     string  `json:"fp"`
	Atoms  int64   `json:"atoms"`
	Dcr    float64 `json:"dcr"`
	// NextIndex is the index of the next receive address of the account, as
	// the export tells it to the device.
	NextIndex  uint32 `json:"nextIndex"`
	BalanceB64 string `json:"balanceB64"`
	BalanceUR  string `json:"balanceUR"`
}

// DeviceBalanceExport carries the balance exports of every account. RateUsd
// is 0 when no rate was available (the device then shows no fiat value).
type DeviceBalanceExport struct {
	Accounts []DeviceBalanceAccount `json:"accounts"`
	RateUsd  float64                `json:"rateUsd"`
	AsOf     int64                  `json:"asOf"`
	FileName string                 `json:"fileName"`
}

// AccountExportEntry is one account a device exported for pairing, checked,
// with its fingerprint for comparison with the one the device shows.
type AccountExportEntry struct {
	Account uint32 `json:"account"`
	Dpub    string `json:"dpub"`
	Name    string `json:"name"`
	Fp      string `json:"fp"`
	// PassphraseActive is set when the device exported the account of a
	// passphrase wallet; Device names the exporter.
	PassphraseActive bool   `json:"passphraseActive,omitempty"`
	Device           string `json:"device,omitempty"`
	// AlreadyImported marks the benign duplicate (same xpub AND same index as
	// an existing account): the UI skips it silently.
	AlreadyImported bool `json:"alreadyImported,omitempty"`
	// Conflict is set when something is WRONG: the same key exists under a
	// different index, or the index is taken by a different key.
	Conflict string `json:"conflict,omitempty"`
}

type ParseAccountExportRequest struct {
	FileB64 string `json:"fileB64,omitempty"`
	// Text is a pasted or scanned UR:DCR-ACCOUNT code, or an account key.
	Text string `json:"text,omitempty"`
	// NewWallet skips the conflict annotation against the currently open
	// wallet: the create-watch-only wizard imports into a wallet that does
	// not exist yet, so the current wallet's accounts are irrelevant.
	NewWallet bool `json:"newWallet,omitempty"`
}

// ParseAccountExportResponse lists the accounts of an export. Device names
// the device the export tells of, empty when it tells none (a bare key).
type ParseAccountExportResponse struct {
	Entries []AccountExportEntry `json:"entries"`
	Device  string               `json:"device,omitempty"`
}

// SigningDeviceRequest names the device a watch-only wallet signs with.
type SigningDeviceRequest struct {
	Device string `json:"device"`
}

type RescanRequest struct {
	BeginHeight int32 `json:"beginHeight"`
}

type RescanResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// WalletStakingInfo represents wallet staking information
type WalletStakingInfo struct {
	// From getstakeinfo
	BlockHeight    int64   `json:"blockHeight"`
	Difficulty     float64 `json:"difficulty"`
	TotalSubsidy   float64 `json:"totalSubsidy"`
	OwnMempoolTix  int32   `json:"ownMempoolTix"`
	Immature       int32   `json:"immature"`
	Unspent        int32   `json:"unspent"`
	Voted          int32   `json:"voted"`
	Revoked        int32   `json:"revoked"`
	UnspentExpired int32   `json:"unspentExpired"`
	PoolSize       int32   `json:"poolSize"`
	AllMempoolTix  int32   `json:"allMempoolTix"`
	// From estimatestakediff
	EstimatedMin      float64 `json:"estimatedMin"`
	EstimatedMax      float64 `json:"estimatedMax"`
	EstimatedExpected float64 `json:"estimatedExpected"`
	// From getstakedifficulty
	CurrentDifficulty float64 `json:"currentDifficulty"`
	NextDifficulty    float64 `json:"nextDifficulty"`
	// From dcrd getblocksubsidy at current height + 1, voters=5
	BlockSubsidyHeight          int64   `json:"blockSubsidyHeight"`
	BlockSubsidyTotal           float64 `json:"blockSubsidyTotal"`
	BlockSubsidyPoS             float64 `json:"blockSubsidyPos"`
	BlockSubsidyPoW             float64 `json:"blockSubsidyPow"`
	BlockSubsidyTreasury        float64 `json:"blockSubsidyTreasury"`
	BlocksUntilSubsidyReduction int64   `json:"blocksUntilSubsidyReduction"`
	SubsidyReductionInterval    int64   `json:"subsidyReductionInterval"`
}
