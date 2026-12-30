// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
	"dcrpulse/pkg/exchangerate"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
)

// The air-gapped device cannot see the chain, so the dashboard reports the
// balance of an account for its display: key=value text the device reads from
// balance.dcr in its Airlock folder or from a UR:DCR-BALANCE code. One export
// carries one account, named by its fingerprint. Display only: nothing on the
// device spends or verifies against these figures.

// deviceBalanceVia is the sender name the device shows beside the balance.
const deviceBalanceVia = "dcrpulse"

// deviceBalanceTimeLayout is how the moment of the export reads on the device.
const deviceBalanceTimeLayout = "2006-01-02 15:04 MST"

// deviceRates queries Kraken through the Tor-aware external transport. The
// export must not depend on per-wallet daemons: watch-only wallets - the main
// consumers - run without a brclientd, so the rate comes from Kraken directly.
var deviceRates = exchangerate.New(ExternalTransport())

// deviceBalanceRate returns a FRESH Kraken DCR/USD price: exactly one ticker
// request per export preparation, no caching. 0 = unavailable; the export
// stays useful and the device hides fiat.
func deviceBalanceRate(ctx context.Context) float64 {
	if !ExchangeRatesEnabled() {
		return 0
	}
	rctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	rate, err := deviceRates.KrakenUSD(rctx, "dcr")
	if err != nil {
		wlltLog.Warnf("Device balance without exchange rate: %v", err)
		return 0
	}
	return rate
}

// nextReceiveIndex asks dcrwallet for the index of the receive address it
// hands out next for an account. The key count of the account listing is not
// it: that one only moves when an address is used on chain.
var nextReceiveIndex = func(ctx context.Context, accountName string) (uint32, error) {
	if rpc.WalletClient == nil {
		return 0, fmt.Errorf("wallet RPC client not initialized")
	}
	raw, err := rpc.WalletClient.RawRequest(ctx, "accountaddressindex", []json.RawMessage{
		jsonStr(accountName), json.RawMessage("0"),
	})
	if err != nil {
		return 0, err
	}
	var index uint32
	if err := json.Unmarshal(raw, &index); err != nil {
		return 0, fmt.Errorf("decode accountaddressindex: %w", err)
	}
	return index, nil
}

// deviceBalanceEntry builds the export of one account. rate is USD per DCR,
// 0 leaves the fiat value out.
//
// nextIndex is the index of the next receive address the wallet hands out for
// the account. A device app that reads it shows that address next.
func deviceBalanceEntry(network string, fp [4]byte, atoms int64, nextIndex uint32, rate float64, now time.Time) (text []byte, code string, err error) {
	b := dcrairgap.Balance{
		Network:   network,
		AccountFP: &fp,
		Atoms:     atoms,
		Fiat:      dcrutil.Amount(atoms).ToCoin() * rate,
		Currency:  "USD",
		Via:       deviceBalanceVia,
		AsOf:      now.UTC().Format(deviceBalanceTimeLayout),
		NextIndex: &nextIndex,
	}
	if text, err = b.Text(); err != nil {
		return nil, "", err
	}
	return text, ur.Encode(dcrairgap.URBalance, text), nil
}

// ErrDeviceShowsNoBalance marks a signing device that takes no balance.
var ErrDeviceShowsNoBalance = errors.New("the signing device of this wallet shows no balance sent to it")

// BuildDeviceBalance assembles the balance exports of the active wallet: one
// per account except dcrwallet's literal "imported" private-key bucket, which
// has no account key and so no fingerprint. It uses no private keys and works
// for watch-only wallets.
func BuildDeviceBalance(ctx context.Context) (*types.DeviceBalanceExport, error) {
	if !walletSigningDevice(ctx).HasBalance() {
		return nil, ErrDeviceShowsNoBalance
	}
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	params, err := chainParams(ctx)
	if err != nil {
		return nil, err
	}
	network, err := dcrairgap.NetworkName(params)
	if err != nil {
		return nil, err
	}
	acctsResp, err := rpc.WalletGrpcClient.Accounts(ctx, &pb.AccountsRequest{})
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	accounts := make([]*pb.AccountsResponse_Account, 0, len(acctsResp.Accounts))
	for _, a := range acctsResp.Accounts {
		if a.AccountName == "imported" {
			continue
		}
		accounts = append(accounts, a)
	}
	sort.Slice(accounts, func(i, j int) bool {
		return accounts[i].AccountNumber < accounts[j].AccountNumber
	})

	rate := deviceBalanceRate(ctx)
	now := time.Now()
	entries := make([]types.DeviceBalanceAccount, 0, len(accounts))
	for _, a := range accounts {
		fp, ferr := accountFingerprint(ctx, a.AccountNumber)
		if ferr != nil {
			// An account the device cannot match is useless to it; skipping
			// it keeps the rest of the export working.
			wlltLog.Warnf("Device balance skips account %q: %v", a.AccountName, ferr)
			continue
		}
		nextIndex, nerr := nextReceiveIndex(ctx, a.AccountName)
		if nerr != nil {
			return nil, fmt.Errorf("next receive address of account %q: %w", a.AccountName, nerr)
		}
		text, code, berr := deviceBalanceEntry(network, fp, a.TotalBalance, nextIndex, rate, now)
		if berr != nil {
			return nil, fmt.Errorf("balance of account %q: %w", a.AccountName, berr)
		}
		entries = append(entries, types.DeviceBalanceAccount{
			Name:       a.AccountName,
			Number:     a.AccountNumber,
			Fp:         hex.EncodeToString(fp[:]),
			Atoms:      a.TotalBalance,
			Dcr:        dcrutil.Amount(a.TotalBalance).ToCoin(),
			NextIndex:  nextIndex,
			BalanceB64: base64.StdEncoding.EncodeToString(text),
			BalanceUR:  code,
		})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no account fingerprints available for the balance export")
	}
	return &types.DeviceBalanceExport{
		Accounts: entries,
		RateUsd:  rate,
		AsOf:     now.Unix(),
		FileName: dcrairgap.BalanceFile,
	}, nil
}
