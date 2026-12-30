// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
)

// MaxImportAccounts is the most accounts one request imports.
const MaxImportAccounts = 64

// maxAccountNameLen is the longest name of an imported account.
const maxAccountNameLen = 50

// firstImportedXpubAccount is the lowest account number dcrwallet gives an
// imported xpub account.
const firstImportedXpubAccount = importedXpubAccountBase

// XpubImportRefusal says why an account import was refused. Status is the
// HTTP status a route answers it with; http.StatusOK stands for an answer in
// the body of a successful response.
type XpubImportRefusal struct {
	Status  int
	Message string
}

func (r *XpubImportRefusal) Error() string { return r.Message }

// walletRawRequest sends a JSON-RPC request to the wallet.
var walletRawRequest = func(ctx context.Context, method string, params []json.RawMessage) (json.RawMessage, error) {
	if rpc.WalletClient == nil {
		return nil, errors.New("wallet RPC client not initialized")
	}
	return rpc.WalletClient.RawRequest(ctx, method, params)
}

// recordXpubAccountIndex and listAccounts are SetXpubAccountIndex and
// FetchAllAccounts, replaceable in tests.
var (
	recordXpubAccountIndex = SetXpubAccountIndex
	listAccounts           = FetchAllAccounts
)

// CheckXpubImport checks an account import against the active wallet: the key
// belongs to the network, the name is free and not reserved, and neither the
// index nor the key is in the wallet already. It returns the account name.
func CheckXpubImport(ctx context.Context, req types.ImportXpubRequest) (string, *XpubImportRefusal) {
	refuse := func(status int, format string, args ...any) (string, *XpubImportRefusal) {
		return "", &XpubImportRefusal{Status: status, Message: fmt.Sprintf(format, args...)}
	}
	xpub := strings.TrimSpace(req.Xpub)
	if err := CheckAccountXpub(ctx, xpub); err != nil {
		return refuse(http.StatusOK, "%s", err.Error())
	}
	name := strings.TrimSpace(req.AccountName)
	if name == "" {
		return refuse(http.StatusBadRequest, "accountName required")
	}
	if len(name) > maxAccountNameLen {
		return refuse(http.StatusBadRequest, "accountName must be %d characters or fewer", maxAccountNameLen)
	}
	if req.AccountIndex != nil {
		if *req.AccountIndex >= importedXpubAccountBase {
			return refuse(http.StatusBadRequest, "accountIndex must be a BIP44 account index (0 to 2147483647)")
		}
		if acct, used := Bip44IndexInUse(ctx, *req.AccountIndex); used {
			return refuse(http.StatusConflict, "BIP44 account index %d is already imported (wallet account %s)", *req.AccountIndex, acct)
		}
	}
	if IsReservedAccountName(name) {
		return refuse(http.StatusBadRequest, "%q is a reserved account name", name)
	}
	accts, err := listAccounts(ctx)
	if err != nil {
		wlltLog.Errorf("Import xpub: list accounts: %v", err)
		return refuse(http.StatusBadGateway, "failed to check existing accounts")
	}
	for _, a := range accts {
		if strings.EqualFold(a.AccountName, name) {
			return refuse(http.StatusConflict, "An account with that name already exists")
		}
	}
	if dupAcct, dup, err := XpubAlreadyImported(ctx, xpub); err == nil && dup {
		return refuse(http.StatusConflict, "this xpub is already imported as account %q", dupAcct)
	}
	return name, nil
}

// ImportXpubAccount adds an account for an extended public key to the active
// wallet and records the BIP44 index the device derives it under. It starts
// no address discovery and no rescan. imported tells whether the account is
// in the wallet, which it can be with an error about its index.
func ImportXpubAccount(ctx context.Context, name, xpub string, index *uint32) (imported bool, err error) {
	// Marshalled, so a quote or backslash cannot break the JSON-RPC request.
	nameParam, _ := json.Marshal(name)
	xpubParam, _ := json.Marshal(xpub)
	if _, err := walletRawRequest(ctx, "importxpub", []json.RawMessage{nameParam, xpubParam}); err != nil {
		return false, fmt.Errorf("import xpub: %w", err)
	}
	if index == nil {
		return true, nil
	}
	accts, err := listAccounts(ctx)
	if err != nil {
		return true, fmt.Errorf("account imported, its device index was not recorded: %w", err)
	}
	for _, a := range accts {
		if strings.EqualFold(a.AccountName, name) && a.AccountNumber >= firstImportedXpubAccount {
			if err := recordXpubAccountIndex(ctx, a.AccountNumber, *index); err != nil {
				return true, fmt.Errorf("account imported, its device index was not recorded: %w", err)
			}
			return true, nil
		}
	}
	return true, errors.New("account imported, but not found to record its device index")
}

// ImportAccounts imports several accounts into the active wallet, one after
// the other, and reports each. One that is refused or fails does not stop the
// rest. It returns how many were imported; address discovery and the rescan
// for them are the caller's.
func ImportAccounts(ctx context.Context, reqs []types.ImportXpubRequest) ([]types.ImportAccountResult, int) {
	results := make([]types.ImportAccountResult, 0, len(reqs))
	gen := WalletGeneration()
	var imported int
	for _, req := range reqs {
		res := types.ImportAccountResult{AccountName: strings.TrimSpace(req.AccountName), AccountIndex: req.AccountIndex}
		switch name, refusal := CheckXpubImport(ctx, req); {
		case WalletGeneration() != gen:
			res.Error = "the active wallet changed"
		case refusal != nil:
			res.Error = refusal.Message
		default:
			var err error
			if res.Imported, err = ImportXpubAccount(ctx, name, strings.TrimSpace(req.Xpub), req.AccountIndex); err != nil {
				wlltLog.Errorf("Import account %q: %v", name, err)
				res.Error = err.Error()
			}
		}
		if res.Imported {
			imported++
		}
		results = append(results, res)
	}
	return results, imported
}
