// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"decred.org/dcrwallet/v5/wallet/txrules"
	"decred.org/dcrwallet/v5/wallet/txsizes"
	"github.com/decred/dcrd/blockchain/stake/v5"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/txscript/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"
	"github.com/decred/dcrd/txscript/v4/stdscript"
	"github.com/decred/dcrd/wire"

	"dcrpulse/internal/services"
)

// MaxInputs bounds a proposal's input count so the framed transaction
// stays far below the Bison Relay message floor.
const MaxInputs = 30

// RequestExpiryBlocks is how many blocks past the tip a payment request
// stays open: 288, about 24 hours at the 5-minute target, on every network.
// The deadline travels with the request, not in the transaction, whose
// coins an expiry height would lock for coinbase maturity. Wire contract:
// cosigners refuse a deadline further out.
const RequestExpiryBlocks = 288

// expirySlackBlocks absorbs tip differences between members' nodes.
const expirySlackBlocks = 12

// UTXO identifies one unspent output of a shared P2SH address. Address
// says which one; HD wallets use it to map the output to its ladder
// index. Empty on the single-address paths.
type UTXO struct {
	TxID          string
	Vout          uint32
	Tree          int8
	Atoms         int64
	Address       string
	Confirmations int64
	// Locked marks an output a live proposal has already claimed, so
	// displays can say the funds are committed rather than spendable.
	Locked bool
}

// Recipient is one payment output of a proposal.
type Recipient struct {
	Address string
	Atoms   int64
}

// BuildSpendParams describes a shared-wallet spend to assemble.
type BuildSpendParams struct {
	UTXOs         []UTXO
	Recipients    []Recipient
	ChangeAddress string
	RedeemScript  []byte
	RelayFeePerKb dcrutil.Amount
	ChainParams   *chaincfg.Params
	// Nonce goes into the first input's sequence number so every request
	// is its own transaction; version 1 transactions give it no meaning.
	Nonce uint32
}

func redeemScriptSize(n int) int {
	// OP_m, n direct 33-byte pushes, OP_n, OP_CHECKMULTISIG.
	return 3 + 34*n
}

func dataPushOverhead(n int) int {
	switch {
	case n <= 75:
		return 1
	case n <= 255:
		return 2
	default:
		return 3
	}
}

func estSigScriptLen(m, redeemLen int) int {
	// One conservative padding byte, m worst-case DER signatures
	// with hash type byte, one push opcode each, then the redeem script push.
	return 1 + m*74 + dataPushOverhead(redeemLen) + redeemLen
}

// EstimateSize returns the worst-case serialized size of tx once every
// input carries m signatures and the redeem script push.
func EstimateSize(tx *wire.MsgTx, m, redeemLen int) int {
	size := tx.SerializeSize()
	want := estSigScriptLen(m, redeemLen)
	for _, in := range tx.TxIn {
		cur := len(in.SignatureScript)
		size += wire.VarIntSerializeSize(uint64(want)) + want
		size -= wire.VarIntSerializeSize(uint64(cur)) + cur
	}
	return size
}

// EstimateSpendSize returns the worst-case serialized size of a spend of numIn
// shared inputs to outputs of the given script sizes, plus one change output of
// changeScriptSize bytes when changeScriptSize > 0. Inputs carry the worst-case
// multisig signature script; outputs are sized exactly from their scripts.
func EstimateSpendSize(numIn int, outputSizes []int, changeScriptSize, m, n int) int {
	sigLen := estSigScriptLen(m, redeemScriptSize(n))
	inSizes := make([]int, numIn)
	for i := range inSizes {
		inSizes[i] = sigLen
	}
	return txsizes.EstimateSerializeSizeFromScriptSizes(inSizes, outputSizes, changeScriptSize)
}

// paymentScript returns the output script for addr. Shared wallets pay only
// standard pubkey-hash (Ds) and script-hash (Dc) addresses.
func paymentScript(addr string, params *chaincfg.Params) (uint16, []byte, error) {
	a, err := stdaddr.DecodeAddress(addr, params)
	if err != nil {
		return 0, nil, fmt.Errorf("invalid address %q: %v", addr, err)
	}
	switch a.(type) {
	case *stdaddr.AddressPubKeyHashEcdsaSecp256k1V0, *stdaddr.AddressScriptHashV0:
	default:
		return 0, nil, fmt.Errorf("address %q is not a standard pubkey-hash (Ds) or script-hash (Dc) address", addr)
	}
	vers, script := a.PaymentScript()
	return vers, script, nil
}

// checkPaymentShape refuses anything but a plain payment: a version 1
// regular transaction without a lock time, with distinct inputs and outputs
// paying Ds or Dc addresses above the dust limit.
func checkPaymentShape(tx *wire.MsgTx) error {
	if tx.Version != wire.TxVersion {
		return fmt.Errorf("this is not a plain payment (transaction version %d)", tx.Version)
	}
	if stake.DetermineTxType(tx) != stake.TxTypeRegular {
		return fmt.Errorf("this is not a plain payment but a stake or treasury transaction")
	}
	if tx.LockTime != 0 {
		return fmt.Errorf("this payment is time-locked")
	}
	if tx.Expiry != wire.NoExpiryValue {
		return fmt.Errorf("a payment must not carry an expiry height; it would lock the recipients' coins")
	}
	if len(tx.TxIn) == 0 || len(tx.TxIn) > MaxInputs {
		return fmt.Errorf("this payment must spend between 1 and %d outputs", MaxInputs)
	}
	seen := make(map[wire.OutPoint]bool, len(tx.TxIn))
	for _, in := range tx.TxIn {
		if seen[in.PreviousOutPoint] {
			return fmt.Errorf("this payment spends the same funds twice")
		}
		seen[in.PreviousOutPoint] = true
	}
	if len(tx.TxOut) == 0 {
		return fmt.Errorf("this payment has no outputs")
	}
	var total int64
	for _, out := range tx.TxOut {
		if out.Version != 0 {
			return fmt.Errorf("this payment has an output of unknown script version %d", out.Version)
		}
		if out.Value <= 0 || out.Value > int64(dcrutil.MaxAmount) {
			return fmt.Errorf("this payment has an output with an invalid amount")
		}
		switch stdscript.DetermineScriptType(out.Version, out.PkScript) {
		case stdscript.STPubKeyHashEcdsaSecp256k1, stdscript.STScriptHash:
		default:
			return fmt.Errorf("this payment has an output that does not pay a Ds or Dc address")
		}
		if txrules.IsDustOutput(out, txrules.DefaultRelayFeePerKb) {
			return fmt.Errorf("this payment has an output below the dust limit")
		}
		total += out.Value
		if total > int64(dcrutil.MaxAmount) {
			return fmt.Errorf("this payment's outputs exceed the total supply")
		}
	}
	return nil
}

// checkPlainPayment is checkPaymentShape plus a fee between the relay floor
// and maxFeeRateMultiple times it, given the inputs' value from this node's
// own view and the size once every input carries m signatures.
func checkPlainPayment(tx *wire.MsgTx, totalIn int64, m, redeemLen int) error {
	if err := checkPaymentShape(tx); err != nil {
		return err
	}
	var totalOut int64
	for _, out := range tx.TxOut {
		totalOut += out.Value
	}
	fee := totalIn - totalOut
	size := EstimateSize(tx, m, redeemLen)
	if size > MaxRawTxHex/2 {
		return fmt.Errorf("this payment exceeds the %d-byte transaction size limit", MaxRawTxHex/2)
	}
	if floor := int64(txrules.FeeForSerializeSize(txrules.DefaultRelayFeePerKb, size)); fee < floor {
		return fmt.Errorf("this payment pays less than the network's minimum fee and would not be relayed")
	}
	ceiling := int64(txrules.FeeForSerializeSize(maxFeeRateMultiple*txrules.DefaultRelayFeePerKb, size))
	if fee > ceiling {
		return fmt.Errorf("this payment pays an unusually high fee (%v); refusing to sign",
			dcrutil.Amount(fee))
	}
	return nil
}

// checkRequestDeadline refuses a payment request without a deadline, one
// whose deadline the next block reaches, or one open for longer than a
// payment request may be.
func checkRequestDeadline(deadline, tip int64) error {
	if deadline <= 0 {
		return fmt.Errorf("this payment request carries no deadline")
	}
	if deadline <= tip+1 {
		return fmt.Errorf("this payment request has already expired")
	}
	if deadline > tip+RequestExpiryBlocks+expirySlackBlocks {
		return fmt.Errorf("this payment request stays open for longer than %d blocks", RequestExpiryBlocks)
	}
	return nil
}

// ProposalExpiryHeight is the block height at which a payment request ends.
// Records from before requests carried their deadline read it from their
// transaction's expiry; false when there is none.
func ProposalExpiryHeight(p *Proposal) (int64, bool) {
	if p.ExpiryHeight > 0 {
		return p.ExpiryHeight, true
	}
	tx, err := DecodeTxHex(p.RawTx)
	if err != nil || tx.Expiry == wire.NoExpiryValue {
		return 0, false
	}
	return int64(tx.Expiry), true
}

// requestExpired reports whether a block at height comes at or past the
// request's deadline.
func requestExpired(p *Proposal, height int64) bool {
	deadline, ok := ProposalExpiryHeight(p)
	return ok && height >= deadline
}

// TargetBlockSeconds is the network's target time between blocks.
func TargetBlockSeconds(network string) (int64, error) {
	params, err := paramsForNetwork(network)
	if err != nil {
		return 0, err
	}
	return int64(params.TargetTimePerBlock / time.Second), nil
}

// SelectUTXOs picks inputs covering targetAtoms plus the estimated fee,
// largest first so the input count stays small. Outputs are costed exactly
// from their script sizes, plus one change output of changeScriptSize bytes.
func SelectUTXOs(utxos []UTXO, targetAtoms int64, outputSizes []int, changeScriptSize, m, n int, relayFeePerKb dcrutil.Amount) ([]UTXO, error) {
	if relayFeePerKb == 0 {
		relayFeePerKb = txrules.DefaultRelayFeePerKb
	}
	sorted := make([]UTXO, len(utxos))
	copy(sorted, utxos)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Atoms > sorted[j].Atoms })

	var sum int64
	for k, u := range sorted {
		if k == MaxInputs {
			return nil, fmt.Errorf("spend would require more than %d inputs", MaxInputs)
		}
		sum += u.Atoms
		size := EstimateSpendSize(k+1, outputSizes, changeScriptSize, m, n)
		fee := txrules.FeeForSerializeSize(relayFeePerKb, size)
		if sum >= targetAtoms+int64(fee) {
			return sorted[:k+1], nil
		}
	}
	return nil, fmt.Errorf("insufficient funds: have %v, need %v plus fees",
		dcrutil.Amount(sum), dcrutil.Amount(targetAtoms))
}

// BuildSpend assembles the unsigned shared-wallet spend. Change returns to
// ChangeAddress (the shared address by convention); sub-dust change is
// folded into the fee. Input value fields are filled from the UTXO set so
// the transaction is self-describing for review.
func BuildSpend(p BuildSpendParams) (*wire.MsgTx, int64, int64, error) {
	m, _, err := ScriptDetails(p.RedeemScript)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(p.UTXOs) == 0 {
		return nil, 0, 0, fmt.Errorf("no inputs selected")
	}
	if len(p.UTXOs) > MaxInputs {
		return nil, 0, 0, fmt.Errorf("more than %d inputs", MaxInputs)
	}
	if len(p.Recipients) == 0 {
		return nil, 0, 0, fmt.Errorf("no recipients")
	}
	relayFee := p.RelayFeePerKb
	if relayFee == 0 {
		relayFee = txrules.DefaultRelayFeePerKb
	}

	tx := wire.NewMsgTx()
	var totalIn int64
	for _, u := range p.UTXOs {
		if u.Atoms <= 0 {
			return nil, 0, 0, fmt.Errorf("input %s:%d has no value", u.TxID, u.Vout)
		}
		h, err := chainhash.NewHashFromStr(u.TxID)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("invalid input txid %q: %v", u.TxID, err)
		}
		op := wire.OutPoint{Hash: *h, Index: u.Vout, Tree: u.Tree}
		tx.AddTxIn(wire.NewTxIn(&op, u.Atoms, nil))
		totalIn += u.Atoms
	}
	if p.Nonce != 0 {
		tx.TxIn[0].Sequence = p.Nonce
	}

	var totalOut int64
	for _, r := range p.Recipients {
		if r.Atoms <= 0 {
			return nil, 0, 0, fmt.Errorf("recipient amount must be positive")
		}
		vers, script, err := paymentScript(r.Address, p.ChainParams)
		if err != nil {
			return nil, 0, 0, err
		}
		out := &wire.TxOut{Value: r.Atoms, Version: vers, PkScript: script}
		if txrules.IsDustOutput(out, relayFee) {
			return nil, 0, 0, fmt.Errorf("%v to %s is below the dust limit", dcrutil.Amount(r.Atoms), r.Address)
		}
		tx.AddTxOut(out)
		totalOut += r.Atoms
	}

	changeVers, changeScript, err := paymentScript(p.ChangeAddress, p.ChainParams)
	if err != nil {
		return nil, 0, 0, err
	}

	sizeNoChange := EstimateSize(tx, m, len(p.RedeemScript))
	changeOutSize := 8 + 2 + wire.VarIntSerializeSize(uint64(len(changeScript))) + len(changeScript)
	feeWithChange := int64(txrules.FeeForSerializeSize(relayFee, sizeNoChange+changeOutSize))

	change := totalIn - totalOut - feeWithChange
	if change > 0 {
		out := &wire.TxOut{Value: change, Version: changeVers, PkScript: changeScript}
		if !txrules.IsDustOutput(out, relayFee) {
			tx.AddTxOut(out)
			if EstimateSize(tx, m, len(p.RedeemScript)) > MaxRawTxHex/2 {
				return nil, 0, 0, fmt.Errorf("this payment exceeds the %d-byte transaction size limit", MaxRawTxHex/2)
			}
			return tx, feeWithChange, change, nil
		}
	}

	if sizeNoChange > MaxRawTxHex/2 {
		return nil, 0, 0, fmt.Errorf("this payment exceeds the %d-byte transaction size limit", MaxRawTxHex/2)
	}
	feeNoChange := int64(txrules.FeeForSerializeSize(relayFee, sizeNoChange))
	if totalIn-totalOut-feeNoChange < 0 {
		return nil, 0, 0, fmt.Errorf("insufficient funds: inputs %v, outputs %v plus fee %v",
			dcrutil.Amount(totalIn), dcrutil.Amount(totalOut), dcrutil.Amount(feeNoChange))
	}
	// The leftover is below the dust threshold or below the with-change
	// fee floor; it rides as extra fee.
	return tx, totalIn - totalOut, 0, nil
}

// DecodeTxHex strictly deserializes a fully serialized transaction.
func DecodeTxHex(txHex string) (*wire.MsgTx, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(txHex))
	if err != nil {
		return nil, fmt.Errorf("invalid transaction hex: %v", err)
	}
	if err := services.TxCountsFit(raw); err != nil {
		return nil, fmt.Errorf("invalid transaction: %v", err)
	}
	r := bytes.NewReader(raw)
	var tx wire.MsgTx
	if err := tx.Deserialize(r); err != nil {
		return nil, fmt.Errorf("invalid transaction: %v", err)
	}
	if r.Len() != 0 {
		return nil, fmt.Errorf("trailing bytes after transaction")
	}
	return &tx, nil
}

// sigPushes tokenizes a P2SH multisig signature script and returns the
// signature pushes preceding the redeem script push. The final push must
// byte-equal the expected redeem script. An empty script means no
// signatures yet and yields no pushes.
func sigPushes(sigScript, redeemScript []byte) ([][]byte, error) {
	if len(sigScript) == 0 {
		return nil, nil
	}
	tok := txscript.MakeScriptTokenizer(0, sigScript)
	var pushes [][]byte
	for tok.Next() {
		// Signature scripts may only push data; OP_0 pushes the empty
		// placeholder the signer leaves for a missing signature.
		if tok.Opcode() > txscript.OP_PUSHDATA4 {
			return nil, fmt.Errorf("non-push opcode in signature script")
		}
		pushes = append(pushes, tok.Data())
	}
	if err := tok.Err(); err != nil {
		return nil, err
	}
	if len(pushes) == 0 {
		return nil, fmt.Errorf("missing redeem script push")
	}
	if !bytes.Equal(pushes[len(pushes)-1], redeemScript) {
		return nil, fmt.Errorf("signature script does not end with the expected redeem script")
	}
	return pushes[:len(pushes)-1], nil
}

// AttributeSigs verifies every signature on input idx against the member
// public keys and returns the members that signed, keyed by lowercase hex
// pubkey. Any signature that fails to verify is an error: a relayed
// transaction must never carry junk that would only surface as a script
// failure at broadcast time.
func AttributeSigs(tx *wire.MsgTx, idx int, redeemScript []byte, memberKeys [][]byte) (map[string]bool, error) {
	if idx < 0 || idx >= len(tx.TxIn) {
		return nil, fmt.Errorf("input index %d out of range", idx)
	}
	pushes, err := sigPushes(tx.TxIn[idx].SignatureScript, redeemScript)
	if err != nil {
		return nil, err
	}
	m, orderedKeys, err := ScriptDetails(redeemScript)
	if err != nil {
		return nil, err
	}
	if len(pushes) > m {
		return nil, fmt.Errorf("input %d has too many signature slots", idx)
	}
	allowed := make(map[string]bool, len(memberKeys))
	for _, pk := range memberKeys {
		allowed[hex.EncodeToString(pk)] = true
	}
	signed := make(map[string]bool)
	lastKey, padded := -1, false
	for _, push := range pushes {
		if len(push) == 0 {
			padded = true
			continue
		}
		if padded {
			return nil, fmt.Errorf("input %d has a signature after padding", idx)
		}
		if len(push) < 9 {
			return nil, fmt.Errorf("input %d carries a malformed signature", idx)
		}
		hashType := txscript.SigHashType(push[len(push)-1])
		if err := txscript.CheckHashTypeEncoding(hashType); err != nil {
			return nil, err
		}
		if err := txscript.CheckSignatureEncoding(push[:len(push)-1]); err != nil {
			return nil, err
		}
		sig, err := ecdsa.ParseDERSignature(push[:len(push)-1])
		if err != nil {
			return nil, fmt.Errorf("input %d carries an unparseable signature: %v", idx, err)
		}
		hash, err := txscript.CalcSignatureHash(redeemScript, hashType, tx, idx, nil)
		if err != nil {
			return nil, err
		}
		matched := false
		for keyIndex, pk := range orderedKeys {
			pub, err := secp256k1.ParsePubKey(pk)
			if err != nil {
				continue
			}
			if sig.Verify(hash, pub) {
				kh := hex.EncodeToString(pk)
				if !allowed[kh] || keyIndex <= lastKey {
					return nil, fmt.Errorf("input %d has duplicate or unordered signatures", idx)
				}
				lastKey = keyIndex
				signed[kh] = true
				matched = true
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("input %d carries a signature from a non-member key", idx)
		}
	}
	if padded && len(pushes) != m {
		return nil, fmt.Errorf("input %d has incomplete padding", idx)
	}
	if len(signed) == m {
		// The version-0 P2SH script is network independent. Execute the actual
		// returned stack, never a normalized/reordered replacement.
		pkScript, err := txscript.NewScriptBuilder().AddOp(txscript.OP_HASH160).
			AddData(dcrutil.Hash160(redeemScript)).AddOp(txscript.OP_EQUAL).Script()
		if err != nil {
			return nil, err
		}
		flags := txscript.ScriptVerifyCleanStack | txscript.ScriptVerifySigPushOnly | txscript.ScriptDiscourageUpgradableNops
		vm, err := txscript.NewEngine(pkScript, tx, idx, flags, 0, nil)
		if err != nil {
			return nil, err
		}
		if err := vm.Execute(); err != nil {
			return nil, fmt.Errorf("input %d multisig script: %w", idx, err)
		}
	}
	return signed, nil
}
