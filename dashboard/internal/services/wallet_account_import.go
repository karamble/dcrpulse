// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/hdkeychain/v3"
	"github.com/karamble/dcrairgap"
)

// accountExportMaxName is the longest account name taken from an export.
const accountExportMaxName = 50

// ParseAccountExport reads what the device exports for pairing: a .dcracct
// file, a scanned UR:DCR-ACCOUNT or UR:DCR-ACCOUNTS code or a bare account
// key, and names the device the export tells of. Every key must be an account
// key of the wallet's network; a Keystone code lists both networks, of which
// the wallet's is kept. Parse-only: nothing is imported.
func ParseAccountExport(ctx context.Context, data []byte) ([]types.AccountExportEntry, dcrairgap.Device, error) {
	params, err := chainParams(ctx)
	if err != nil {
		return nil, 0, err
	}
	return parseAccountExport(data, params)
}

// ErrOtherSigningDevice marks an export of another device than the one the
// wallet signs with.
var ErrOtherSigningDevice = errors.New("the export is from another device than the one this wallet signs with")

// CheckExportDevice refuses an export that names another device than the
// active watch-only wallet signs with.
func CheckExportDevice(ctx context.Context, exported dcrairgap.Device) error {
	if exported.String() == "" || !ActiveWalletIsWatchOnly(ctx) {
		return nil
	}
	if bound := walletSigningDevice(ctx); bound != exported {
		return fmt.Errorf("%w: the wallet is paired with a %s, the export is from a %s", ErrOtherSigningDevice, deviceLabel(bound), deviceLabel(exported))
	}
	return nil
}

// deviceLabel names a device in messages.
func deviceLabel(d dcrairgap.Device) string {
	switch d {
	case dcrairgap.DevicePassport:
		return "Passport Prime"
	case dcrairgap.DeviceKeystone:
		return "Keystone"
	}
	return "device"
}

func parseAccountExport(data []byte, params *chaincfg.Params) ([]types.AccountExportEntry, dcrairgap.Device, error) {
	pairing, err := dcrairgap.ParsePairing(data)
	if err != nil {
		return nil, 0, err
	}
	accounts := pairing.Accounts
	entries := make([]types.AccountExportEntry, 0, len(accounts))
	for _, a := range accounts {
		exported, err := dcrairgap.Params(a.Network)
		if err != nil {
			return nil, 0, err
		}
		if exported.Net != params.Net {
			if pairing.Device == dcrairgap.DeviceKeystone {
				continue
			}
			return nil, 0, fmt.Errorf("the export is for %s, this wallet runs on %s", a.Network, params.Name)
		}
		name := a.Name
		if len(name) > accountExportMaxName {
			name = strings.ToValidUTF8(name[:accountExportMaxName], "")
		}
		entries = append(entries, types.AccountExportEntry{
			Account:          a.Index,
			Dpub:             a.XPub,
			Name:             name,
			Fp:               hex.EncodeToString(a.Fingerprint[:]),
			PassphraseActive: a.PassphraseActive,
			Device:           a.Device,
		})
	}
	if len(entries) == 0 {
		return nil, 0, fmt.Errorf("the export holds no account for %s", params.Name)
	}
	return entries, pairing.Device, nil
}

// parseAccountXpub decodes an account extended public key for params and
// refuses a private key.
func parseAccountXpub(s string, params *chaincfg.Params) (*hdkeychain.ExtendedKey, error) {
	key, err := hdkeychain.NewKeyFromString(s, params)
	if err != nil {
		return nil, fmt.Errorf("invalid extended public key for this network: %v", err)
	}
	if key.IsPrivate() {
		return nil, fmt.Errorf("this is a PRIVATE key, refusing")
	}
	return key, nil
}

// CheckAccountXpub checks s against the connected network, so a key for
// another network, a corrupt key or a private key is refused before anything
// is created from it.
func CheckAccountXpub(ctx context.Context, s string) error {
	params, err := chainParams(ctx)
	if err != nil {
		return err
	}
	_, err = parseAccountXpub(s, params)
	return err
}

// XpubAlreadyImported reports whether an existing account is backed by the
// same extended public key. Keys are compared by their serialized pubkey, not
// the base58 string, so differing metadata cannot mask a duplicate.
func XpubAlreadyImported(ctx context.Context, dpub string) (string, bool, error) {
	params, err := chainParams(ctx)
	if err != nil {
		return "", false, err
	}
	candidate, err := parseAccountXpub(dpub, params)
	if err != nil {
		return "", false, err
	}
	cand := candidate.SerializedPubKey()
	if rpc.WalletGrpcClient == nil {
		return "", false, fmt.Errorf("wallet gRPC client not initialized")
	}
	accts, err := rpc.WalletGrpcClient.Accounts(ctx, &pb.AccountsRequest{})
	if err != nil {
		return "", false, err
	}
	for _, a := range accts.Accounts {
		// The literal "imported" bucket holds single keys, not an xpub.
		if a.AccountName == "imported" {
			continue
		}
		existing, xerr := GetAccountExtendedPubKey(ctx, a.AccountNumber)
		if xerr != nil {
			continue
		}
		key, kerr := hdkeychain.NewKeyFromString(existing, params)
		if kerr != nil {
			continue
		}
		if bytes.Equal(key.SerializedPubKey(), cand) {
			return a.AccountName, true, nil
		}
	}
	return "", false, nil
}

// AnnotateAccountExportConflicts classifies each entry against the existing
// accounts. Same xpub AND same BIP44 index = the benign duplicate
// (AlreadyImported; the UI skips it silently). A PARTIAL match - the same key
// under a different index, or the index held by a different key - sets
// Conflict, because that means the device export and the wallet disagree and
// the user must look. Name collisions are neither: the name is an editable
// suggestion. Best-effort: if the wallet is unreachable the entries stay
// unannotated and the import-time guards decide.
func AnnotateAccountExportConflicts(ctx context.Context, entries []types.AccountExportEntry) {
	params, err := chainParams(ctx)
	if err != nil || rpc.WalletGrpcClient == nil {
		return
	}
	accts, err := rpc.WalletGrpcClient.Accounts(ctx, &pb.AccountsRequest{})
	if err != nil {
		return
	}
	type existingAccount struct {
		name   string
		pubkey []byte
		index  uint32
		hasIdx bool
	}
	var existing []existingAccount
	for _, a := range accts.Accounts {
		// The literal "imported" bucket holds single keys, not an xpub.
		if a.AccountName == "imported" {
			continue
		}
		xp, xerr := GetAccountExtendedPubKey(ctx, a.AccountNumber)
		if xerr != nil {
			continue
		}
		key, kerr := hdkeychain.NewKeyFromString(xp, params)
		if kerr != nil {
			continue
		}
		ea := existingAccount{name: a.AccountName, pubkey: key.SerializedPubKey()}
		if idx, ierr := Bip44AccountIndex(ctx, a.AccountNumber); ierr == nil {
			ea.index, ea.hasIdx = idx, true
		}
		existing = append(existing, ea)
	}

	for i := range entries {
		key, kerr := hdkeychain.NewKeyFromString(entries[i].Dpub, params)
		if kerr != nil {
			continue
		}
		pub := key.SerializedPubKey()

		matchedKey := false
		for _, ea := range existing {
			if !bytes.Equal(ea.pubkey, pub) {
				continue
			}
			matchedKey = true
			if ea.hasIdx && ea.index == entries[i].Account {
				entries[i].AlreadyImported = true
			} else {
				entries[i].Conflict = fmt.Sprintf(
					"this key is already imported as account %q under a different index - check the device export", ea.name)
			}
			break
		}
		if matchedKey {
			continue
		}
		for _, ea := range existing {
			if ea.hasIdx && ea.index == entries[i].Account {
				entries[i].Conflict = fmt.Sprintf(
					"account index %d is already used by account %q with a DIFFERENT key - something is wrong", entries[i].Account, ea.name)
				break
			}
		}
	}
}
