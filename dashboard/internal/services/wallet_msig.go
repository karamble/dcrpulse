// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"decred.org/dcrwallet/v5/rpc/walletrpc"
	"decred.org/dcrwallet/v5/wallet/udb"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/dcrutil/v4"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
	"dcrpulse/internal/utils"
)

// ImportMsigScript registers a redeem script with the wallet so the P2SH
// address is watched. Freshly created scripts skip the rescan (nothing to
// find yet); a restore rescans from just before the recorded creation
// height. Re-importing an existing script is a no-op so activation and
// restore stay idempotent.
func ImportMsigScript(ctx context.Context, scriptHex string, rescan bool, scanFrom int64) error {
	if rpc.WalletClient == nil {
		return fmt.Errorf("wallet RPC client not initialized")
	}
	params := make([]json.RawMessage, 0, 3)
	for _, v := range []interface{}{scriptHex, rescan, scanFrom} {
		p, err := json.Marshal(v)
		if err != nil {
			return err
		}
		params = append(params, p)
	}
	_, err := rpc.WalletClient.RawRequest(ctx, "importscript", params)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "already exist") {
		return nil
	}
	return err
}

// SharedUTXO is one unspent output paying a shared P2SH address. Address
// identifies which one, so ladder wallets can map an output back to its
// derivation index.
type SharedUTXO struct {
	TxID          string `json:"txid"`
	Vout          uint32 `json:"vout"`
	Tree          int8   `json:"tree"`
	Atoms         int64  `json:"atoms"`
	Confirmations int64  `json:"confirmations"`
	Address       string `json:"address"`
	Locked        bool   `json:"locked,omitempty"`
}

// ListSharedUTXOs returns every unspent output paying the given shared
// addresses, including unconfirmed ones. Imported script outputs are
// watched by the wallet from the moment importscript runs. The wallet
// fails the whole call when any address is unknown to it, so callers
// must only pass imported addresses.
func ListSharedUTXOs(ctx context.Context, addresses []string) ([]SharedUTXO, error) {
	if rpc.WalletClient == nil {
		return nil, fmt.Errorf("wallet RPC client not initialized")
	}
	if len(addresses) == 0 {
		return nil, nil
	}
	params := make([]json.RawMessage, 0, 3)
	for _, v := range []interface{}{0, 9999999, addresses} {
		p, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		params = append(params, p)
	}
	raw, err := rpc.WalletClient.RawRequest(ctx, "listunspent", params)
	if err != nil {
		return nil, fmt.Errorf("listunspent: %w", err)
	}
	var rows []struct {
		TxID          string  `json:"txid"`
		Vout          uint32  `json:"vout"`
		Tree          int8    `json:"tree"`
		Amount        float64 `json:"amount"`
		Confirmations int64   `json:"confirmations"`
		Address       string  `json:"address"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	utxos := make([]SharedUTXO, 0, len(rows))
	for _, row := range rows {
		amt, err := dcrutil.NewAmount(row.Amount)
		if err != nil {
			return nil, fmt.Errorf("invalid amount for %s:%d: %v", row.TxID, row.Vout, err)
		}
		utxos = append(utxos, SharedUTXO{
			TxID:          row.TxID,
			Vout:          row.Vout,
			Tree:          row.Tree,
			Atoms:         int64(amt),
			Confirmations: row.Confirmations,
			Address:       row.Address,
		})
	}
	return utxos, nil
}

// MsigTxConfirmations reports whether the wallet has seen txid and with
// how many confirmations (0 = mempool). known is false when the wallet
// does not know the transaction at all; that is a normal answer, not an
// error.
func MsigTxConfirmations(ctx context.Context, txid string) (int64, bool, error) {
	client := rpc.WalletClient
	if client == nil {
		return 0, false, fmt.Errorf("wallet RPC client not initialized")
	}
	param, err := json.Marshal(txid)
	if err != nil {
		return 0, false, err
	}
	raw, err := client.RawRequest(ctx, "gettransaction", []json.RawMessage{param})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no information") {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("gettransaction: %w", err)
	}
	var info struct {
		Confirmations int64 `json:"confirmations"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return 0, false, err
	}
	return info.Confirmations, true, nil
}

// MsigPrevInput hands signrawtransaction a prevout it may not be able to
// resolve on its own (unconfirmed funding, pruned backend). The redeem
// script is never passed: without raw private keys dcrwallet ignores it
// and always resolves redeem scripts from its own store, which is why the
// script must be imported before signing.
type MsigPrevInput struct {
	TxID         string `json:"txid"`
	Vout         uint32 `json:"vout"`
	Tree         int8   `json:"tree"`
	ScriptPubKey string `json:"scriptPubKey"`
}

// SignMsigTransaction adds this wallet's signatures to the shared multisig
// inputs of rawTxHex and returns the updated transaction without
// broadcasting it. Unlock discipline mirrors SignAndPublishTransaction:
// signing authority is the per-account unlock of the account whose key
// participates. The returned hex is authoritative; the complete flag is
// ignored because dcrwallet reports partially signed multisig inputs as
// complete by design.
func SignMsigTransaction(ctx context.Context, rawTxHex string, prevInputs []MsigPrevInput, account uint32, passphrase []byte) (string, error) {
	if err := spendGuard(); err != nil {
		return "", err
	}
	if rpc.WalletClient == nil || rpc.WalletGrpcClient == nil {
		return "", fmt.Errorf("wallet RPC clients not initialized")
	}
	defer utils.Zero(passphrase)

	beginUnlockedOp()
	defer endUnlockedOp()

	didUnlock, err := unlockAccountForSpend(ctx, account, passphrase)
	if err != nil {
		return "", err
	}
	if didUnlock {
		defer func() {
			relockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := rpc.WalletGrpcClient.LockAccount(relockCtx, &walletrpc.LockAccountRequest{AccountNumber: account}); err != nil {
				wlltLog.Errorf("SignMsigTransaction: lock account %d: %v", account, err)
			}
		}()
	}

	txParam, err := json.Marshal(rawTxHex)
	if err != nil {
		return "", err
	}
	inputsParam, err := json.Marshal(prevInputs)
	if err != nil {
		return "", err
	}
	raw, err := rpc.WalletClient.RawRequest(ctx, "signrawtransaction", []json.RawMessage{txParam, inputsParam})
	if err != nil {
		return "", fmt.Errorf("signrawtransaction: %w", err)
	}
	var res struct {
		Hex    string `json:"hex"`
		Errors []struct {
			TxID  string `json:"txid"`
			Vout  uint32 `json:"vout"`
			Error string `json:"error"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	for _, e := range res.Errors {
		wlltLog.Warnf("SignMsigTransaction: input %s:%d: %s", e.TxID, e.Vout, e.Error)
	}
	if res.Hex == "" {
		return "", fmt.Errorf("signrawtransaction returned no transaction")
	}
	return res.Hex, nil
}

// WalletTipHeight returns the wallet's best block height, used to record
// a shared wallet's creation height for bounded restore rescans.
func WalletTipHeight(ctx context.Context) (int64, error) {
	if rpc.WalletClient == nil {
		return 0, fmt.Errorf("wallet RPC client not initialized")
	}
	_, height, err := rpc.WalletClient.GetBestBlock(ctx)
	return height, err
}

// SyncAccountAddressIndex fast-forwards the wallet's derived-address
// cursor for one account branch. Shared-wallet restore runs this before
// validateaddress so a seed-restored wallet recognizes its own key even
// though the address never appeared on-chain as P2PKH.
// SignMsigMessage signs one message with the key behind address, which must
// belong to the given account. Shared wallets use it to attest to a roster:
// the signature proves the account's holder signed off on a key set, and any
// other participant can check it against the account's xpub alone.
//
// Same per-account unlock discipline as SignMsigTransaction: dcrwallet encrypts
// per account, so a wallet-wide unlock would leave this key unusable. It is
// also the general sign path behind SignAddressMessage.
func SignMsigMessage(ctx context.Context, account uint32, address, message string, passphrase []byte) (string, error) {
	if rpc.WalletGrpcClient == nil {
		return "", fmt.Errorf("wallet gRPC client not initialized")
	}
	defer utils.Zero(passphrase)

	beginUnlockedOp()
	defer endUnlockedOp()

	didUnlock, err := unlockAccountForSpend(ctx, account, passphrase)
	// The wallet has it now; nothing below needs the passphrase.
	utils.Zero(passphrase)
	if err != nil {
		return "", err
	}
	if didUnlock {
		defer func() {
			relockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := rpc.WalletGrpcClient.LockAccount(relockCtx, &walletrpc.LockAccountRequest{AccountNumber: account}); err != nil {
				wlltLog.Errorf("SignMsigMessage: lock account %d: %v", account, err)
			}
		}()
	}

	resp, err := rpc.WalletGrpcClient.SignMessages(ctx, &walletrpc.SignMessagesRequest{
		Messages: []*walletrpc.SignMessagesRequest_Message{{Address: address, Message: message}},
	})
	if err != nil {
		return "", fmt.Errorf("SignMessages: %w", err)
	}
	replies := resp.GetReplies()
	if len(replies) != 1 {
		return "", fmt.Errorf("SignMessages returned %d replies, want 1", len(replies))
	}
	if e := replies[0].GetError(); e != "" {
		return "", fmt.Errorf("sign %s: %s", address, e)
	}
	sig := replies[0].GetSignature()
	if len(sig) == 0 {
		return "", fmt.Errorf("wallet returned an empty signature for %s", address)
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func SyncAccountAddressIndex(ctx context.Context, accountName string, branch, index uint32) error {
	if rpc.WalletClient == nil {
		return fmt.Errorf("wallet RPC client not initialized")
	}
	params := make([]json.RawMessage, 0, 3)
	for _, v := range []interface{}{accountName, branch, index} {
		p, err := json.Marshal(v)
		if err != nil {
			return err
		}
		params = append(params, p)
	}
	_, err := rpc.WalletClient.RawRequest(ctx, "accountsyncaddressindex", params)
	return err
}

// WalletAccounts lists the wallet's seed accounts through gRPC, failing
// when the wallet does not answer instead of reporting no accounts. The
// imported account and xpub-imported accounts are left out: none of them
// is derived from the seed.
func WalletAccounts(ctx context.Context) ([]types.AccountInfo, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	resp, err := rpc.WalletGrpcClient.Accounts(ctx, &walletrpc.AccountsRequest{})
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	out := make([]types.AccountInfo, 0, len(resp.Accounts))
	for _, a := range resp.Accounts {
		if a.AccountNumber >= udb.ImportedAddrAccount {
			continue
		}
		out = append(out, types.AccountInfo{AccountName: a.AccountName, AccountNumber: a.AccountNumber})
	}
	return out, nil
}

// WalletCoinType reports the coin type the wallet derives its accounts under.
func WalletCoinType(ctx context.Context) (uint32, error) {
	if rpc.WalletGrpcClient == nil {
		return 0, fmt.Errorf("wallet gRPC client not initialized")
	}
	resp, err := rpc.WalletGrpcClient.CoinType(ctx, &walletrpc.CoinTypeRequest{})
	if err != nil {
		return 0, fmt.Errorf("read the wallet's coin type: %w", err)
	}
	return resp.CoinType, nil
}

// WalletAccountDiscoveryRunning reports whether the wallet is still
// discovering its accounts or addresses, while its coin type may still
// change.
func WalletAccountDiscoveryRunning() bool {
	return RestoreDiscoveryActive() || GetSyncSnapshot().Phase == SyncPhaseDiscoverAddresses
}

// AddressesReceived reports which of the given addresses ever received
// anything, spent or not, from the wallet's own transaction history
// (getreceivedbyaddress counts every credit the wallet recorded).
func AddressesReceived(ctx context.Context, addrs []string) (map[string]bool, error) {
	if rpc.WalletClient == nil {
		return nil, fmt.Errorf("wallet RPC client not initialized")
	}
	used := make(map[string]bool)
	for _, a := range addrs {
		addr, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		raw, err := rpc.WalletClient.RawRequest(ctx, "getreceivedbyaddress", []json.RawMessage{addr, json.RawMessage("0")})
		if err != nil {
			return nil, fmt.Errorf("received by %s: %w", a, err)
		}
		var amount float64
		if err := json.Unmarshal(raw, &amount); err != nil {
			return nil, fmt.Errorf("received by %s: %w", a, err)
		}
		if amount > 0 {
			used[a] = true
		}
	}
	return used, nil
}

// MsigWalletTx is one of the wallet's own transactions as the shared-wallet
// history reads it: the raw transaction and the inputs that spent outputs
// the wallet recorded, with their values.
type MsigWalletTx struct {
	TxID      string
	Raw       []byte
	Height    int32 // -1 while unmined
	Timestamp int64
	Debits    []MsigWalletDebit
}

// MsigWalletDebit is an input spending an output the wallet recorded.
type MsigWalletDebit struct {
	Index      uint32
	PrevAmount int64
}

// MsigWalletTransactions lists the wallet's transactions from startHeight on,
// mined and unmined, from its own store; it needs no block explorer, so it
// works on a full node and in SPV mode alike.
func MsigWalletTransactions(ctx context.Context, startHeight int32) ([]MsigWalletTx, error) {
	client := rpc.WalletGrpcClient
	if client == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	stream, err := client.GetTransactions(ctx, &walletrpc.GetTransactionsRequest{
		StartingBlockHeight: startHeight,
		EndingBlockHeight:   -1,
	})
	if err != nil {
		return nil, fmt.Errorf("list the wallet's transactions: %w", err)
	}
	var out []MsigWalletTx
	add := func(details []*walletrpc.TransactionDetails, height int32, blockTime int64) {
		for _, t := range details {
			h, err := chainhash.NewHash(t.GetHash())
			if err != nil {
				continue
			}
			tx := MsigWalletTx{TxID: h.String(), Raw: t.GetTransaction(), Height: height, Timestamp: t.GetTimestamp()}
			if blockTime > 0 {
				tx.Timestamp = blockTime
			}
			for _, d := range t.GetDebits() {
				tx.Debits = append(tx.Debits, MsigWalletDebit{Index: d.GetIndex(), PrevAmount: d.GetPreviousAmount()})
			}
			out = append(out, tx)
		}
	}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("list the wallet's transactions: %w", err)
		}
		if mb := resp.GetMinedTransactions(); mb != nil {
			add(mb.GetTransactions(), mb.GetHeight(), mb.GetTimestamp())
		}
		add(resp.GetUnminedTransactions(), -1, 0)
	}
	return out, nil
}
