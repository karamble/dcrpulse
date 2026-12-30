// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
	"dcrpulse/internal/types"
	"github.com/karamble/dcrairgap"
)

// decodeSignedTxInput resolves the request's signed-transaction bytes. A
// hardware-wallet file is uploaded base64-encoded (binary-safe, since the Passport
// ".dcrtx" file is raw serialized bytes); pasted hex, scanned UR parts or a
// "=== ... ===" export come through as plain text.
func decodeSignedTxInput(b64, text string) ([]byte, error) {
	if strings.TrimSpace(b64) != "" {
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return nil, fmt.Errorf("invalid base64 file data")
		}
		return data, nil
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("signedTx or signedTxB64 required")
	}
	return []byte(text), nil
}

// fileOrText returns what a device handed over: the bytes of its file, sent
// as base64, or else the text of its scanned or pasted code.
func fileOrText(fileB64, text string) ([]byte, error) {
	if b64 := strings.TrimSpace(fileB64); b64 != "" {
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(data) == 0 {
			return nil, fmt.Errorf("invalid base64 file data")
		}
		return data, nil
	}
	if text = strings.TrimSpace(text); text != "" {
		return []byte(text), nil
	}
	return nil, fmt.Errorf("a file or a code is required")
}

// decodeSignRequestInput returns the optional sign request of a signed
// transaction, or nil when none was sent.
func decodeSignRequestInput(b64 string) ([]byte, error) {
	if strings.TrimSpace(b64) == "" {
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(data) == 0 {
		return nil, fmt.Errorf("invalid base64 sign request")
	}
	return data, nil
}

// DecodeSignedTransactionHandler decodes a signed transaction (file or pasted hex)
// into a preview for the user to verify. It uses no private keys and is allowed for
// watch-only wallets.
func DecodeSignedTransactionHandler(w http.ResponseWriter, r *http.Request) {
	if rpc.WalletGrpcClient == nil || rpc.DecodeMessageClient == nil {
		walletUnavailable(w)
		return
	}
	var req types.DecodeSignedTxRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	data, err := decodeSignedTxInput(req.SignedTxB64, req.SignedTx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	request, err := decodeSignRequestInput(req.SignRequestB64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	preview, err := services.PreviewSignedTransaction(ctx, data, request)
	if err != nil {
		if services.IsDaemonUnreachable(err) {
			respondDaemonError(w, r, services.LogComponentDcrwallet, err)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, preview)
}

// BroadcastSignedTransactionHandler publishes an already-signed transaction. It
// uses no private keys and is allowed for watch-only wallets.
func BroadcastSignedTransactionHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	var req types.BroadcastSignedTxRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	data, err := decodeSignedTxInput(req.SignedTxB64, req.SignedTx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	txBytes, tx, err := services.ParseSignedTransaction(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	request, err := decodeSignRequestInput(req.SignRequestB64)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if request != nil {
		if err := services.CheckSignedAgainstRequest(request, tx); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	txHash, err := services.BroadcastSignedTransaction(ctx, txBytes)
	if err != nil {
		low := strings.ToLower(err.Error())
		switch {
		case services.IsDaemonUnreachable(err):
			respondDaemonError(w, r, services.LogComponentDcrwallet, err)
		case strings.Contains(low, "missing") || strings.Contains(low, "orphan") || strings.Contains(low, "spent"):
			http.Error(w, err.Error(), http.StatusConflict)
		default:
			wlltLog.Errorf("BroadcastSignedTransaction failed: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, types.BroadcastSignedTxResponse{TxHash: txHash})
}

// ParseAccountExportHandler reads a device account export (a .dcracct file,
// a UR:DCR-ACCOUNT code or an account key) into entries for the import UI.
// Parse-only: nothing is imported and the export holds public keys only.
func ParseAccountExportHandler(w http.ResponseWriter, r *http.Request) {
	var req types.ParseAccountExportRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	data, err := fileOrText(req.FileB64, req.Text)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	entries, device, err := services.ParseAccountExport(ctx, data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The create-new-wallet wizard imports into a wallet that does not exist
	// yet; the open wallet's accounts and device must not flag its entries.
	if !req.NewWallet {
		if err := services.CheckExportDevice(ctx, device); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		services.AnnotateAccountExportConflicts(ctx, entries)
	}
	writeJSON(w, types.ParseAccountExportResponse{Entries: entries, Device: device.String()})
}

// SigningDeviceHandler records the air-gapped device the active watch-only
// wallet signs with.
func SigningDeviceHandler(w http.ResponseWriter, r *http.Request) {
	var req types.SigningDeviceRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	device, err := dcrairgap.ParseDevice(req.Device)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := services.SetSigningDevice(ctx, device); err != nil {
		if errors.Is(err, services.ErrNotWatchOnly) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		wlltLog.Errorf("SetSigningDevice failed: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, types.SigningDeviceRequest{Device: device.String()})
}

// DeviceBalanceHandler exports the balance of every account for an air-gapped
// device's display, each as balance.dcr file bytes and as a UR code. It uses no private keys and is allowed for watch-only
// wallets.
func DeviceBalanceHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	export, err := services.BuildDeviceBalance(ctx)
	if err != nil {
		if errors.Is(err, services.ErrDeviceShowsNoBalance) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if services.IsDaemonUnreachable(err) {
			respondDaemonError(w, r, services.LogComponentDcrwallet, err)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, export)
}

// BuildSignRequestHandler constructs an unsigned transaction and returns it as
// a sign request for an air-gapped hardware wallet, as file bytes and UR codes. It uses no
// private keys and is allowed for watch-only wallets.
func BuildSignRequestHandler(w http.ResponseWriter, r *http.Request) {
	if rpc.WalletGrpcClient == nil || rpc.DecodeMessageClient == nil {
		walletUnavailable(w)
		return
	}
	var req types.ConstructTransactionRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	recipients, err := resolveTxOutputs(ctx, &req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	export, err := services.BuildSignRequest(ctx, req.SourceAccount, recipients, req.SendAll)
	if err != nil {
		if services.IsDaemonUnreachable(err) {
			respondDaemonError(w, r, services.LogComponentDcrwallet, err)
			return
		}
		// A transaction the device would refuse and a missing BIP44 index of
		// an imported xpub account are for the user to fix.
		if errors.Is(err, services.ErrSignRequestRefused) || strings.Contains(err.Error(), "BIP44 account index") {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, export)
}

// AirgapMessageRequestHandler builds a request for an air-gapped device to
// sign a message with the key of one of the wallet's addresses. It uses no
// private keys and is meant for watch-only wallets.
func AirgapMessageRequestHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	var req types.AirgapMessageRequestInput
	if !decodeRequest(w, r, &req) {
		return
	}
	address := strings.TrimSpace(req.Address)
	if address == "" || req.Message == "" {
		http.Error(w, "address and message are required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	out, err := services.BuildMessageSignRequest(ctx, address, req.Message)
	switch {
	case err == nil:
		writeJSON(w, out)
	case errors.Is(err, services.ErrInvalidAddress), errors.Is(err, services.ErrAddressNotOwned),
		errors.Is(err, services.ErrMessageNotSignable), strings.Contains(err.Error(), "BIP44 account index"):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		respondDaemonError(w, r, services.LogComponentDcrwallet, err)
	}
}

// AirgapMessageSignatureHandler reads the device's answer to a message
// request and returns the signature once it verifies for the address and
// message that were sent.
func AirgapMessageSignatureHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	var req types.AirgapMessageSignatureInput
	if !decodeRequest(w, r, &req) {
		return
	}
	address := strings.TrimSpace(req.Address)
	if address == "" || req.Message == "" {
		http.Error(w, "address and message are required", http.StatusBadRequest)
		return
	}
	data, err := fileOrText(req.SignatureB64, req.SignatureText)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	sig, err := services.ReadMessageSignature(ctx, data, address, req.Message)
	switch {
	case err == nil:
		writeJSON(w, sig)
	case errors.Is(err, services.ErrMessageSignatureRefused):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		respondDaemonError(w, r, services.LogComponentDcrwallet, err)
	}
}

// AirgapScanFrameHandler reads the QR code on one camera frame for the
// browser's scanner, which has no decoder of its own. A frame without a
// readable code answers with empty text.
func AirgapScanFrameHandler(w http.ResponseWriter, r *http.Request) {
	var req types.ScanFrameRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	data, err := base64.StdEncoding.DecodeString(req.ImageB64)
	if err != nil {
		http.Error(w, "invalid base64 image data", http.StatusBadRequest)
		return
	}
	text, err := services.DecodeQRImage(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, types.ScanFrameResponse{Text: text})
}

// AirgapURProgressHandler tells how far the UR codes scanned so far get toward
// one resource. The browser collects the frames of an animated code and asks
// here when to stop; the import routes decode the frames themselves.
func AirgapURProgressHandler(w http.ResponseWriter, r *http.Request) {
	var req types.URProgressRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	fraction, complete, err := services.URProgress(req.Parts)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, types.URProgressResponse{Fraction: fraction, Complete: complete})
}
