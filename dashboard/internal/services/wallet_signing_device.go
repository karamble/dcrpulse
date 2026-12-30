// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"fmt"

	"dcrpulse/internal/config"

	"github.com/karamble/dcrairgap"
)

// ErrNotWatchOnly marks a request that needs a watch-only wallet.
var ErrNotWatchOnly = errors.New("the active wallet is not a watch-only wallet")

// storedSigningDevice returns the device recorded in a wallet's config. A
// wallet without one, or with a name no longer known, signs with the Passport.
func storedSigningDevice(cfg *config.WalletCfg) dcrairgap.Device {
	var name string
	_, _ = cfg.Get(config.KeySigningDevice, &name)
	return signingDeviceOf(name)
}

// signingDeviceOf returns the device of a stored name.
func signingDeviceOf(name string) dcrairgap.Device {
	if d, err := dcrairgap.ParseDevice(name); err == nil {
		return d
	}
	return dcrairgap.DevicePassport
}

// SigningDevice returns the air-gapped device the active wallet signs with.
func SigningDevice(ctx context.Context) dcrairgap.Device {
	name := ActiveWalletName()
	network, err := CurrentNetwork(ctx)
	if name == "" || err != nil {
		return dcrairgap.DevicePassport
	}
	cfg, err := config.LoadWalletCfg(network, name)
	if err != nil {
		return dcrairgap.DevicePassport
	}
	return storedSigningDevice(cfg)
}

// walletSigningDevice is SigningDevice, replaceable in tests.
var walletSigningDevice = SigningDevice

// activeSigningDeviceName names the active wallet's device, empty for a
// wallet that holds its own keys.
func activeSigningDeviceName(ctx context.Context) string {
	if !ActiveWalletIsWatchOnly(ctx) {
		return ""
	}
	return SigningDevice(ctx).String()
}

// SetSigningDevice records the device the active watch-only wallet signs with.
func SetSigningDevice(ctx context.Context, d dcrairgap.Device) error {
	if d.String() == "" {
		return errors.New("unknown signing device")
	}
	if !ActiveWalletIsWatchOnly(ctx) {
		return ErrNotWatchOnly
	}
	name := ActiveWalletName()
	network, err := CurrentNetwork(ctx)
	if name == "" || err != nil {
		return fmt.Errorf("wallet config not available")
	}
	cfg, err := config.LoadWalletCfg(network, name)
	if err != nil {
		return err
	}
	if err := cfg.Set(config.KeySigningDevice, d.String()); err != nil {
		return err
	}
	return cfg.Save()
}
