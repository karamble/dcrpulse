// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import axios from 'axios';

import { subscribeJSON, SubscribeOpts } from './socket';
import { downloadBlob } from '../utils/files';

const API_BASE_URL = '/api';

const api = axios.create({
  baseURL: API_BASE_URL,
  timeout: 25000, // 25 seconds to accommodate wallet rescans
  withCredentials: true, // send the app-password session cookie (same-origin)
  headers: {
    'Content-Type': 'application/json',
  },
});

// When the optional app-password gate is enabled and the session is missing or
// expired, the backend replies 401. The AuthGate registers a handler here so
// any API call routes a 401 back to the login screen.
let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: (() => void) | null) {
  onUnauthorized = fn;
}

api.interceptors.response.use(
  (resp) => resp,
  (error) => {
    // Only re-lock on the app-password gate's OWN 401 (tagged with the
    // X-Dashboard-Auth header), never on a downstream daemon/wallet 401 such as
    // a wallet's public-passphrase prompt after a wallet switch.
    if (
      error?.response?.status === 401 &&
      error.response.headers?.['x-dashboard-auth'] === 'required' &&
      onUnauthorized
    ) {
      onUnauthorized();
    }
    return Promise.reject(error);
  },
);

// authFetch wraps native fetch for the two services that bypass this axios
// instance (explorer, treasury); it routes a 401 to the same login handler so
// session expiry on those pages also bounces to the login screen.
export async function authFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const res = await fetch(input, { credentials: 'same-origin', ...init });
  if (res.status === 401 && res.headers.get('x-dashboard-auth') === 'required' && onUnauthorized) {
    onUnauthorized();
  }
  return res;
}

export interface NodeStatus {
  status: string;
  syncProgress: number;
  version: string;
  syncPhase: string;
  syncMessage: string;
}

export interface RecentBlock {
  height: number;
  hash: string;
  timestamp: number; // Unix timestamp
}

export interface BlockchainInfo {
  blockHeight: number;
  blockHash: string;
  difficulty: number;
  chainSize: number;
  blockTime: string;
  recentBlocks: RecentBlock[];
}

export interface NetworkInfo {
  peerCount: number;
  hashrate: string;
  networkHashPS: number;
}

export interface Peer {
  id: number;
  address: string;
  protocol: string;
  latency: string;
  connTime: string;
  traffic: string;
  version: string;
  isSyncNode: boolean;
  inbound: boolean;
  tor: boolean;
}

// Amounts are DCR, converted from atoms by the backend. A figure dcrd could
// not supply is absent rather than zero.
export interface SupplyInfo {
  circulatingSupply?: number;
  stakedSupply?: number;
  stakedPercent: number;
  exchangeRate: string;
  treasurySize?: number;
  mixedPercent: string;
}

export interface StakingInfo {
  ticketPrice: number;
  nextTicketPrice: number;
  poolSize: number;
  lockedDCR: number;
  participationRate: number;
  allMempoolTix: number;
  immature: number;
  live: number;
  voted: number;
  missed: number;
  revoked: number;
}

export interface MempoolInfo {
  size: number;
  bytes: number;
  txCount: number;
  totalFee: number;
  averageFeeRate: number;
  tickets: number;
  votes: number;
  revocations: number;
  regularTxs: number;
  coinJoinTxs: number;
}

export interface DashboardData {
  nodeStatus: NodeStatus;
  blockchainInfo: BlockchainInfo;
  networkInfo: NetworkInfo;
  peers: Peer[];
  supplyInfo: SupplyInfo;
  stakingInfo: StakingInfo;
  mempoolInfo: MempoolInfo;
  lastUpdate: string;
  // Sections that failed this poll and came back zeroed, so a card can say
  // unavailable instead of rendering a zero as if it were a reading.
  degraded?: string[];
}

// API functions
export const getDashboardData = async (): Promise<DashboardData> => {
  const response = await api.get<DashboardData>('/dashboard');
  return response.data;
};

export interface HealthStatus {
  status: string;
  rpcConnected: boolean;
  walletRPCConnected: boolean;
  dcrdTLS: boolean;
  walletTLS: boolean;
}

export const getHealth = async (): Promise<HealthStatus> => {
  const response = await api.get<HealthStatus>('/health');
  return response.data;
};

// Wallet Types
export interface WalletStatus {
  status: string;
  syncProgress: number;
  syncHeight: number;
  bestBlockHash: string;
  version: string;
  unlocked: boolean;
  daemonConnected: boolean;
  rescanInProgress: boolean;
  syncMessage: string;
  isWatchOnly: boolean;
  // signingDevice names the air-gapped device a watch-only wallet signs with.
  signingDevice?: string;
}

export interface AccountInfo {
  accountName: string;
  totalBalance: number;
  spendableBalance: number;
  immatureBalance: number;
  unconfirmedBalance: number;
  lockedByTickets: number;
  votingAuthority: number;
  immatureCoinbaseRewards: number;
  immatureStakeGeneration: number;
  accountNumber: number;
  // Per-account encryption state: accountUnlocked means the account's signing
  // key is currently usable (a running mixer/autobuyer or a pending spend).
  accountEncrypted: boolean;
  accountUnlocked: boolean;
  // Reserved accounts (mixed/unmixed/lightning/dex/imported) cannot be renamed.
  reserved?: boolean;
  // A shared wallet's dedicated key account; spend selectors hide it because
  // it never holds direct funds.
  sharedWallet?: boolean;
  // Real BIP44 account index for an imported xpub account (accountNumber >= 2^31),
  // recorded at import. Absent for normal accounts (accountNumber is the index).
  bip44Index?: number;
  // Wallet-wide totals (only on primary AccountInfo)
  cumulativeTotal?: number;
  totalSpendable?: number;
  totalLockedByTickets?: number;
}

export interface WalletTransaction {
  txid: string;
  amount: number;
  fee?: number;
  confirmations: number;
  blockHash?: string;
  blockTime?: number;
  time: string;
  category: string; // "send", "receive", "immature", "generate", "vspfee"
  txType: string;   // "regular", "ticket", "vote", "revocation"
  address?: string;
  account?: string;
  vout: number;
  generated?: boolean;
  isMixed?: boolean; // true if from CoinJoin/StakeShuffle
  isVSPFee?: boolean; // true if VSP fee payment
  relatedTicket?: string; // For VSP fees: the ticket txid this fee is for
  // Ticket-specific fields
  blockHeight?: number;         // Block height where transaction was confirmed
  isTicketMature?: boolean;     // For votes: whether the 256-block maturity period has passed
  blocksUntilSpendable?: number; // For votes: remaining blocks until funds are spendable (0 if already spendable)
  isChannelFunding?: boolean;   // LN channel open funding tx
  isChannelClose?: boolean;     // LN channel close settlement
  dexSwap?: TxDexSwap;          // bisonw trade this tx belongs to (DEX unlocked only)
}

// TxDexMatch is one match a DEX swap tx settles (bisonw's atomic qty and rate).
export interface TxDexMatch {
  qty: number;
  rate: number;
  status: string;
  active?: boolean;
  revoked?: boolean;
  refunded?: boolean;
}

// TxDexSwap mirrors Go's types.TxDexSwap: bisonw's record of a wallet tx it
// made for a DEX trade.
export interface TxDexSwap {
  role: 'swap' | 'redeem' | 'refund' | 'funding';
  foldedInto?: string; // funding: the swap tx row that carries it
  orderId: string;
  host: string;
  baseId: number;
  quoteId: number;
  baseSymbol: string;
  quoteSymbol: string;
  baseConv: number;
  quoteConv: number;
  sell: boolean;
  matches?: TxDexMatch[];
  fundingTxId?: string;
  fundingFee?: number; // DCR
}

export interface TransactionListResponse {
  transactions: WalletTransaction[];
  total: number;
}

export interface WalletAddress {
  address: string;
  account: string;
  used: boolean;
  path: string;
}

// WalletStakingInfo mirrors Go's types.WalletStakingInfo (/api/wallet/dashboard).
// Distinct from StakingInfo above, which is network-wide staking data from
// /api/dashboard; the two share five field names but are not interchangeable.
export interface WalletStakingInfo {
  blockHeight: number;
  difficulty: number;
  totalSubsidy: number;
  ownMempoolTix: number;
  immature: number;
  unspent: number;
  voted: number;
  revoked: number;
  unspentExpired: number;
  poolSize: number;
  allMempoolTix: number;
  estimatedMin: number;
  estimatedMax: number;
  estimatedExpected: number;
  currentDifficulty: number;
  nextDifficulty: number;
  blockSubsidyHeight: number;
  blockSubsidyTotal: number;
  blockSubsidyPos: number;
  blockSubsidyPow: number;
  blockSubsidyTreasury: number;
  blocksUntilSubsidyReduction: number;
  subsidyReductionInterval: number;
}

export interface WalletDashboardData {
  walletStatus: WalletStatus;
  accountInfo: AccountInfo;
  accounts: AccountInfo[];
  stakingInfo?: WalletStakingInfo;
  lastUpdate: string;
}

export interface ImportXpubRequest {
  xpub: string;
  accountName: string;
  accountIndex?: number;
  rescan: boolean;
}

export interface ImportXpubResponse {
  success: boolean;
  message: string;
  accountNum?: number;
}

// Wallet API Functions
export const getWalletStatus = async (): Promise<WalletStatus> => {
  const response = await api.get<WalletStatus>('/wallet/status');
  return response.data;
};

export const getWalletDashboard = async (): Promise<WalletDashboardData> => {
  const response = await api.get<WalletDashboardData>('/wallet/dashboard');
  return response.data;
};

export const importXpub = async (
  xpub: string,
  accountName: string,
  accountIndex: number | undefined,
  rescan: boolean,
): Promise<ImportXpubResponse> => {
  const body: ImportXpubRequest = { xpub, accountName, rescan };
  // Only send the index when the user supplied one (monitor-only xpubs omit it).
  if (accountIndex !== undefined) body.accountIndex = accountIndex;
  const response = await api.post<ImportXpubResponse>('/wallet/importxpub', body);
  return response.data;
};

// AccountImport is one account to add to the active wallet from an account
// key; accountIndex is the index the signing device derives it under.
export interface AccountImport {
  xpub: string;
  accountName: string;
  accountIndex?: number;
}

// AccountImportResult reports one account of importAccounts. error may be set
// beside imported when the account is in the wallet without its device index.
export interface AccountImportResult {
  accountName: string;
  accountIndex?: number;
  imported: boolean;
  error?: string;
}

// importAccounts adds several accounts in one request and answers when all are
// in the wallet. The wallet scans for their history once, afterwards.
export const importAccounts = async (accounts: AccountImport[]): Promise<AccountImportResult[]> => {
  const response = await api.post<{ results: AccountImportResult[] }>('/wallet/import-accounts', { accounts });
  return response.data.results || [];
};

export interface NextAddressResponse {
  address: string;
  accountNumber: number;
  // Number of the address on the account's receive branch, when known.
  index?: number;
}

export const getAccounts = async (): Promise<AccountInfo[]> => {
  const response = await api.get<AccountInfo[]>('/wallet/accounts');
  return response.data;
};

export const createAccount = async (
  accountName: string,
  passphrase: string,
): Promise<{ accountNumber: number }> => {
  const response = await api.post<{ accountNumber: number }>('/wallet/create-account', {
    accountName,
    passphrase,
  });
  return response.data;
};

export const renameAccount = async (accountNumber: number, newName: string): Promise<void> => {
  await api.post('/wallet/rename-account', { accountNumber, newName });
};

// Reserved account names a rename may still claim. A restored wallet gets its
// accounts back as "account-1", "account-2"..., and every feature finds its
// account by name, so claiming the name first lets the feature adopt the
// recovered account instead of creating an empty duplicate beside it.
export const getClaimableAccountNames = async (): Promise<string[]> => {
  const response = await api.get<string[]>('/wallet/claimable-account-names');
  return response.data ?? [];
};

export const getAccountExtendedPubKey = async (accountNumber: number): Promise<string> => {
  const response = await api.get<{ xpub: string }>('/wallet/account-extended-pubkey', {
    params: { accountNumber },
  });
  return response.data.xpub;
};

// Privacy / Mixer
export interface PrivacyStatus {
  configured: boolean;
  mixedAccount?: number;
  changeAccount?: number;
  mixerRunning: boolean;
  lastError?: string;
}

export interface MixerEvent {
  timestamp: string;
  level: 'info' | 'warn' | 'error';
  message: string;
  // wallet: raw dcrwallet mixer log lines; dashboard: queue and round updates.
  source: 'wallet' | 'dashboard';
}

// Mixpool queue (dcrd 2.2 getmixpoolinfo). Amounts are DCR.
export interface MixpoolTally {
  requests: number;
  outputs: number;
  input: number;
}

export interface MixpoolGroup {
  mixAmount: number;
  scriptClass: string;
  txVersion: number;
  lockTime: number;
  pairingFlags: number;
  requests: number;
  outputs: number;
  input: number;
  mine: MixpoolTally;
  enoughPeers: boolean;
}

export interface MixpoolRequest {
  hash: string;
  identity: string;
  mixAmount: number;
  outputs: number;
  input: number;
  utxos: number;
  expiry: number;
  mine: boolean;
}

// The round that started last and is still mixing; its requests stay in the
// pool until their mix spends them, so they are kept out of the queue.
export interface MixpoolRunning {
  // Unix seconds the round started.
  epoch: number;
  requests: number;
  outputs: number;
  input: number;
  mine: MixpoolTally;
}

export type MixpoolUnavailableReason = 'loading' | 'unsupported' | 'unreachable' | 'error';

export interface MixpoolSnapshot {
  available: boolean;
  reason?: MixpoolUnavailableReason;
  // error: dcrd's message when getmixpoolinfo itself failed.
  error?: string;
  updatedAt: string;
  // Unix seconds; epochSeconds, nextEpoch and minPeers are 0 when unavailable.
  epochSeconds: number;
  nextEpoch: number;
  minPeers: number;
  // groups, totals, mine and requests cover only the round at nextEpoch.
  groups: MixpoolGroup[];
  totals: MixpoolTally;
  mine: MixpoolTally;
  running?: MixpoolRunning;
  requests?: MixpoolRequest[];
}

export interface MixRoundGroup {
  mixAmount: number;
  requests: number;
  mine: number;
  enoughPeers: boolean;
}

export interface MixRound {
  // Unix seconds the round started.
  epoch: number;
  groups: MixRoundGroup[];
  totals: MixpoolTally;
  mine: MixpoolTally;
  // Outcomes of our requests in this round.
  mixed: number;
  notMixed: number;
  pending: number;
}

export const getMixpool = async (): Promise<MixpoolSnapshot> => {
  const response = await api.get<MixpoolSnapshot>('/wallet/privacy/mixpool');
  return { ...response.data, groups: response.data.groups ?? [] };
};

// Closed rounds, oldest first; kept in memory, so empty after a restart.
export const getMixpoolHistory = async (): Promise<MixRound[]> => {
  const response = await api.get<MixRound[] | null>('/wallet/privacy/mixpool/history');
  return response.data ?? [];
};

export const getPrivacyStatus = async (): Promise<PrivacyStatus> => {
  const response = await api.get<PrivacyStatus>('/wallet/privacy/status');
  return response.data;
};

export const setupPrivacy = async (
  passphrase: string,
): Promise<{ mixedAccount: number; changeAccount: number }> => {
  const response = await api.post<{ mixedAccount: number; changeAccount: number }>(
    '/wallet/privacy/setup',
    { passphrase },
  );
  return response.data;
};

export const startMixer = async (passphrase: string): Promise<void> => {
  await api.post('/wallet/privacy/start', { passphrase });
};

export const stopMixer = async (): Promise<void> => {
  await api.post('/wallet/privacy/stop');
};

export const subscribeMixerEvents = (
  onEvent: (e: MixerEvent) => void,
  opts?: SubscribeOpts,
): (() => void) => subscribeJSON<MixerEvent>('/api/wallet/privacy/events', onEvent, opts);

export const getNextAddress = async (account: number): Promise<NextAddressResponse> => {
  const response = await api.get<NextAddressResponse>('/wallet/next-address', {
    params: { account },
  });
  return response.data;
};

export interface ValidateAddressResponse {
  isValid: boolean;
  isMine: boolean;
  accountNumber: number;
  // isInternal marks a change address; index is its position on that branch.
  isInternal: boolean;
  index: number;
}

// TxRecipient is one recipient/amount pair; a transaction can pay several at once.
export interface TxRecipient {
  address: string;
  amountAtoms: number;
}

export interface ConstructTransactionRequest {
  sourceAccount: number;
  address: string;
  amountAtoms: number;
  outputs?: TxRecipient[];
  sendAll: boolean;
}

export interface ConstructTransactionResponse {
  unsignedTxHex: string;
  inputsTotalAtoms: number;
  outputsTotalAtoms: number;
  changeAtoms: number;
  feeAtoms: number;
  totalDebitedAtoms: number;
  estimatedSignedSize: number;
}

export interface SignPublishTransactionResponse {
  txHash: string;
}

export const validateAddress = async (address: string): Promise<ValidateAddressResponse> => {
  const response = await api.get<ValidateAddressResponse>('/wallet/validate-address', {
    params: { address },
  });
  return response.data;
};

// ChainModeStatus is the stack's sync mode: a full node or SPV. handover marks a
// full node that is still catching up while the wallet syncs over SPV.
export interface ChainModeStatus {
  mode: 'full' | 'spv';
  handover: boolean;
  dcrdSynced: boolean;
  walletSync: 'spv' | 'rpc';
}

export const getChainMode = async (): Promise<ChainModeStatus> => {
  const response = await api.get<ChainModeStatus>('/wallet/chain-mode');
  return response.data;
};

// setChainMode restarts the wallet daemons when switching to SPV, which takes a
// while, hence the long timeout.
export const setChainMode = async (mode: 'full' | 'spv'): Promise<ChainModeStatus> => {
  const response = await api.post<ChainModeStatus>('/wallet/chain-mode', { mode }, { timeout: 120000 });
  return response.data;
};

// signMessage signs message with the key behind one of the wallet's addresses
// and returns the signature in base64.
export const signMessage = async (address: string, message: string, passphrase: string): Promise<string> => {
  const response = await api.post<{ signature: string }>('/wallet/sign-message', { address, message, passphrase });
  return response.data.signature;
};

// verifyMessage checks a base64 signature of message against address.
export const verifyMessage = async (address: string, message: string, signature: string): Promise<boolean> => {
  const response = await api.post<{ valid: boolean }>('/wallet/verify-message', { address, message, signature });
  return response.data.valid;
};

// scanQrFrame sends one camera frame (JPEG, base64) and returns the text of
// the QR code on it, or '' when none could be read.
export const scanQrFrame = async (imageB64: string): Promise<string> => {
  const response = await api.post<{ text: string }>('/wallet/airgap/scan-frame', { imageB64 });
  return response.data.text || '';
};

// UrProgress tells how far scanned UR codes get toward one resource, from 0
// to 1, and whether they complete it.
export interface UrProgress {
  fraction: number;
  complete: boolean;
}

// checkUrProgress asks the node whether the scanned frames of an animated
// code suffice. It rejects frames that cannot belong to one code.
export const checkUrProgress = async (parts: string[]): Promise<UrProgress> => {
  const response = await api.post<UrProgress>('/wallet/airgap/ur-progress', { parts });
  return response.data;
};

// AirgapMessageRequest is a request for an air-gapped hardware wallet to sign
// a message, as UR codes and, for a device that reads files, as .dcrmsg file
// bytes with their name.
export interface AirgapMessageRequest {
  device: string;
  requestB64: string;
  requestParts: string[];
  fileName: string;
  accountFp: string;
}

export const buildAirgapMessageRequest = async (address: string, message: string): Promise<AirgapMessageRequest> => {
  const response = await api.post<AirgapMessageRequest>('/wallet/airgap/message-request', { address, message });
  return response.data;
};

// AirgapSignatureInput is the device's answer: its file as base64 or its
// scanned UR:DCR-SIGNATURE code as text.
export interface AirgapSignatureInput {
  signatureB64?: string;
  signatureText?: string;
}

// readAirgapMessageSignature returns the base64 signature once the server has
// verified it for the address and message that were sent for signing.
export const readAirgapMessageSignature = async (
  input: AirgapSignatureInput,
  address: string,
  message: string,
): Promise<string> => {
  const response = await api.post<{ signature: string }>('/wallet/airgap/message-signature', {
    ...input,
    address,
    message,
  });
  return response.data.signature;
};

export const constructTransaction = async (req: ConstructTransactionRequest): Promise<ConstructTransactionResponse> => {
  const response = await api.post<ConstructTransactionResponse>('/wallet/construct-transaction', req);
  return response.data;
};

export const signPublishTransaction = async (
  sourceAccount: number,
  unsignedTxHex: string,
  passphrase: string,
): Promise<SignPublishTransactionResponse> => {
  const response = await api.post<SignPublishTransactionResponse>('/wallet/sign-publish-transaction', {
    sourceAccount,
    unsignedTxHex,
    passphrase,
  });
  return response.data;
};

export interface SignedTxPreviewOutput {
  index: number;
  address?: string;
  addresses?: string[];
  amountAtoms: number;
  scriptClass: string;
  isMine: boolean;
  isChange?: boolean;
}

export interface SignedTxPreview {
  txid: string;
  sizeBytes: number;
  inputsTotalAtoms: number;
  outputsTotalAtoms: number;
  feeAtoms: number;
  feeKnown: boolean;
  // requestChecked: the transaction is the one its sign request asked for and
  // its signatures verify.
  requestChecked?: boolean;
  outputs: SignedTxPreviewOutput[];
  txHex: string;
}

export interface BroadcastSignedTxResponse {
  txHash: string;
}

// SignedTxInput carries a signed transaction as either base64 of a hardware-wallet
// file's raw bytes (signedTxB64, binary-safe, used for an uploaded .dcrtx file) or
// plain text (signedTx: a hex string, scanned UR:DCR-SIGNED-TX parts or a
// "=== ... ===" export). signRequestB64 is the sign request the transaction
// answers: when set, the server refuses a transaction that does not match it.
export interface SignedTxInput {
  signedTxB64?: string;
  signedTx?: string;
  signRequestB64?: string;
}

export const decodeSignedTransaction = async (input: SignedTxInput): Promise<SignedTxPreview> => {
  const response = await api.post<SignedTxPreview>('/wallet/decode-signed-transaction', input);
  return response.data;
};

export const broadcastSignedTransaction = async (input: SignedTxInput): Promise<BroadcastSignedTxResponse> => {
  const response = await api.post<BroadcastSignedTxResponse>('/wallet/broadcast-signed-transaction', input);
  return response.data;
};

// SignRequestExport carries the sign request an air-gapped hardware wallet
// signs: the request itself (the .dcrtx file of a device that reads files,
// and what a signed transaction is checked against) and the UR codes the
// device scans (one part per frame of an animated QR code), plus the same
// amount/fee summary the send preview shows.
export interface SignRequestExport {
  device: string;
  signRequestB64: string;
  signRequestParts: string[];
  accountFp?: string;
  inputsTotalAtoms: number;
  outputsTotalAtoms: number;
  changeAtoms: number;
  feeAtoms: number;
  totalDebitedAtoms: number;
  estimatedSignedSize: number;
}

export const buildSignRequest = async (req: ConstructTransactionRequest): Promise<SignRequestExport> => {
  const response = await api.post<SignRequestExport>('/wallet/build-sign-request', req);
  return response.data;
};

// DeviceBalanceAccount is the balance export of one account for an air-gapped
// device's display: balance.dcr file bytes and the same text as a UR code.
export interface DeviceBalanceAccount {
  name: string;
  number: number;
  fp: string;
  atoms: number;
  dcr: number;
  // Index of the account's next receive address, as the export tells it to
  // the device.
  nextIndex: number;
  balanceB64: string;
  balanceUR: string;
}

// rateUsd is 0 when no rate was available (no fiat value on the device).
export interface DeviceBalanceExport {
  accounts: DeviceBalanceAccount[];
  rateUsd: number;
  asOf: number;
  fileName: string;
}

export const fetchDeviceBalance = async (): Promise<DeviceBalanceExport> => {
  const response = await api.get<DeviceBalanceExport>('/wallet/device-balance');
  return response.data;
};

// AccountExportEntry is one account a device exported for pairing, checked
// server-side. alreadyImported marks the benign duplicate (same key and index,
// skipped silently); conflict is set when something is WRONG (the same key
// under a different index, or the index taken by a different key).
export interface AccountExportEntry {
  account: number;
  dpub: string;
  name: string;
  fp: string;
  passphraseActive?: boolean;
  device?: string;
  alreadyImported?: boolean;
  conflict?: string;
}

// AccountExportInput is a .dcracct file as base64, or text: a pasted or
// scanned pairing code or an account key.
export interface AccountExportInput {
  fileB64?: string;
  text?: string;
}

// newWallet skips the conflict annotation against the currently open wallet
// (used by the create-watch-only wizard, which imports into a wallet that does
// not exist yet).
// AccountExport lists the accounts of an export. device names the device the
// export tells of, empty when it tells none (a bare account key).
export interface AccountExport {
  entries: AccountExportEntry[];
  device: string;
}

export const parseAccountExport = async (input: AccountExportInput, newWallet = false): Promise<AccountExport> => {
  const response = await api.post<{ entries: AccountExportEntry[]; device?: string }>('/wallet/parse-account-export', {
    ...input,
    newWallet,
  });
  return { entries: response.data.entries || [], device: response.data.device || '' };
};

// setSigningDevice records the device the active watch-only wallet signs with.
export const setSigningDevice = async (device: string): Promise<void> => {
  await api.post('/wallet/signing-device', { device });
};

export const triggerRescan = async (): Promise<any> => {
  const response = await api.post('/wallet/rescan', { beginHeight: 0 });
  return response.data;
};

export interface SyncProgressData {
  isRescanning: boolean;
  scanHeight: number;
  chainHeight: number;
  progress: number;
  message: string;
  phase?: string;
  daemonConnected?: boolean;
  peerCount?: number;
  cfiltersStart?: number;
  cfiltersEnd?: number;
  headersCount?: number;
  // Unix seconds. firstHeaderTime is the timestamp of the FIRST header
  // received in this sync cycle; lastHeaderTime is the most recent. Their
  // difference is a usable wall-clock elapsed for the headers-fetch phase.
  firstHeaderTime?: number;
  lastHeaderTime?: number;
}

export const getSyncProgress = async (): Promise<SyncProgressData> => {
  const response = await api.get<SyncProgressData>('/wallet/sync-progress');
  return response.data;
};

// WebSocket streaming for rescan progress. The server pushes the current
// snapshot on connect, so no refetch is needed on reconnect.
export const streamRescanProgress = (
  onProgress: (data: SyncProgressData) => void,
  opts?: SubscribeOpts,
): (() => void) =>
  subscribeJSON<SyncProgressData>('/api/wallet/grpc/stream-rescan', onProgress, opts);

export const getWalletTransactions = async (count: number = 50, from: number = 0): Promise<TransactionListResponse> => {
  const response = await api.get<TransactionListResponse>(`/wallet/transactions?count=${count}&from=${from}`);
  return response.data;
};

// exportWalletCsv downloads a Decrediton-format CSV export of the wallet's
// transaction history or statistics. The full-history Balances exports can take
// a while, so a long per-request timeout is used.
export const exportWalletCsv = async (type: string) => {
  return api.get(`/wallet/export?type=${encodeURIComponent(type)}`, {
    responseType: 'blob',
    timeout: 300000,
  });
};

// Wallet Creation/Loader Types
export interface WalletExistsResponse {
  exists: boolean;
}

export interface WalletLoadedResponse {
  loaded: boolean;
  error?: string;
}

export interface GenerateSeedRequest {
  // Seed length in BYTES (not words). Zero or unset -> dcrwallet's
  // recommended 32 bytes -> 33-word Decred-standard mnemonic.
  seedLength?: number;
}

export interface GenerateSeedResponse {
  seedMnemonic: string; // 33-word mnemonic phrase
  seedHex: string;      // Hex-encoded seed
}

export interface CreateWalletRequest {
  name?: string;                     // Optional: target wallet name; empty uses the default wallet
  publicPassphrase: string;          // Optional: Encrypts wallet database for viewing
  confirmPublicPassphrase: string;   // Must equal publicPassphrase when public is non-empty
  privatePassphrase: string;         // Required: Encrypts private keys for spending
  confirmPrivatePassphrase: string;  // Must equal privatePassphrase
  seedHex: string;                   // Required: Hex-encoded seed
  discoverAccounts: boolean;         // True when restoring from existing seed
  watchOnly?: boolean;               // True to create a watching-only wallet from extendedPubKey (no seed)
  extendedPubKey?: string;           // Required when watchOnly: dpub/tpub extended public key
  accountIndex?: number;             // Optional: BIP44 index of extendedPubKey's device account (offline signing)
  signingDevice?: string;            // Optional when watchOnly: the air-gapped device the wallet signs with
}

export interface CreateWalletResponse {
  success: boolean;
  message?: string;
}

export interface OpenWalletRequest {
  publicPassphrase: string; // Optional: Wallet database passphrase (empty if wallet created without one)
}

export interface OpenWalletResponse {
  success: boolean;
  message?: string;
}

// Wallet Creation/Loader API Functions
export const checkWalletExists = async (): Promise<WalletExistsResponse> => {
  const response = await api.get<WalletExistsResponse>('/wallet/exists');
  return response.data;
};

export const checkWalletLoaded = async (): Promise<WalletLoadedResponse> => {
  const response = await api.get<WalletLoadedResponse>('/wallet/loaded');
  return response.data;
};

// generateSeed lets dcrwallet pick the recommended length by default
// (zero -> 32 bytes -> 33-word mnemonic). Pass a non-zero byte count only if
// you need a non-standard seed length.
export const generateSeed = async (seedLength: number = 0): Promise<GenerateSeedResponse> => {
  const response = await api.post<GenerateSeedResponse>('/wallet/generate-seed', { seedLength });
  return response.data;
};

export const decodeSeed = async (userInput: string): Promise<{ seedHex: string }> => {
  const response = await api.post<{ seedHex: string }>('/wallet/decode-seed', { userInput });
  return response.data;
};

export const createWallet = async (request: CreateWalletRequest): Promise<CreateWalletResponse> => {
  const response = await api.post<CreateWalletResponse>('/wallet/create', request);
  return response.data;
};

export const openWallet = async (request: OpenWalletRequest): Promise<OpenWalletResponse> => {
  const response = await api.post<OpenWalletResponse>('/wallet/open', request);
  return response.data;
};

// Multi-wallet API

export interface WalletInfo {
  name: string;
  network: string;
  hasDb: boolean;
  isDefault: boolean;
  isWatchOnly: boolean;
  signingDevice?: string;
  isPrivacy: boolean;
  lastAccess?: number;
  active: boolean;
  hasLightning: boolean;
  hasBisonRelay: boolean;
  hasDex: boolean;
}

export interface ListWalletsResponse {
  wallets: WalletInfo[];
  active: string;
}

export const listWallets = async (): Promise<ListWalletsResponse> => {
  const response = await api.get<ListWalletsResponse>('/wallets');
  return { wallets: response.data.wallets ?? [], active: response.data.active ?? '' };
};

// selectWallet relaunches the dcrwallet daemon against the chosen wallet, which
// can take several seconds; callers should show a switching state.
export const selectWallet = async (name: string, publicPassphrase = ''): Promise<{ success: boolean; active: string }> => {
  const response = await api.post<{ success: boolean; active: string }>('/wallets/select', { name, publicPassphrase });
  return response.data;
};

export const closeActiveWallet = async (): Promise<{ success: boolean }> => {
  const response = await api.post<{ success: boolean }>('/wallet/close', {});
  return response.data;
};

export const createNamedWallet = async (request: CreateWalletRequest): Promise<CreateWalletResponse> => {
  const response = await api.post<CreateWalletResponse>('/wallets/create', request);
  return response.data;
};

export const deleteWallet = async (name: string): Promise<{ success: boolean }> => {
  const response = await api.post<{ success: boolean }>('/wallets/delete', { name });
  return response.data;
};

export const getMixerDebug = async (): Promise<{ enabled: boolean }> => {
  const response = await api.get<{ enabled: boolean }>('/wallet/mixer/debug');
  return response.data;
};

export const setMixerDebug = async (enabled: boolean): Promise<{ enabled: boolean }> => {
  const response = await api.post<{ enabled: boolean }>('/wallet/mixer/debug', { enabled });
  return response.data;
};

// Staking / VSP

export interface VSPInfo {
  host: string;
  pubkey: string;
  network: string;
  apiVersions?: number[];
  feePercentage: number;
  vspdVersion?: string;
  blockHeight?: number;
  networkProportion?: number;
  voting?: number;
  voted?: number;
  expired?: number;
  missed?: number;
  outdated?: boolean;
}

export interface PurchaseTicketsRequest {
  account: number;
  numTickets: number;
  vspHost: string;
  vspPubkey: string;
  changeAccount: number;
  passphrase: string;
}

export interface PurchaseTicketsResponse {
  ticketHashes: string[];
  splitTxHash?: string;
}

export interface ListVSPsResponse {
  vsps: VSPInfo[];
  usedVSPs: VSPInfo[];
  registryEnabled: boolean;
  registryError?: string;
}

export const listVSPs = async (): Promise<ListVSPsResponse> => {
  const response = await api.get<ListVSPsResponse>('/wallet/staking/vsps');
  return response.data;
};

export const getVSPInfo = async (host: string): Promise<VSPInfo> => {
  const response = await api.get<VSPInfo>(`/wallet/staking/vsp-info?host=${encodeURIComponent(host)}`);
  return response.data;
};

// A privacy/mixed purchase is dispatched to a background worker and answered
// with HTTP 202 { async: true }; the result then arrives over the
// purchase-events WebSocket. A plain purchase completes synchronously and
// returns its ticket hashes directly.
export type PurchaseTicketsResult = PurchaseTicketsResponse | { async: true };

export const isAsyncPurchase = (r: PurchaseTicketsResult): r is { async: true } =>
  (r as { async?: boolean }).async === true;

export const purchaseTickets = async (
  req: PurchaseTicketsRequest,
): Promise<PurchaseTicketsResult> => {
  const response = await api.post<PurchaseTicketsResponse | { async?: boolean }>(
    '/wallet/staking/purchase',
    req,
  );
  if (response.status === 202 || (response.data as { async?: boolean })?.async) {
    return { async: true };
  }
  return response.data as PurchaseTicketsResponse;
};

export interface PurchaseEvent {
  timestamp: string;
  level: 'info' | 'warn' | 'error';
  message: string;
  kind: 'progress' | 'done' | 'error';
  ticketHashes?: string[];
  splitTxHash?: string;
}

export interface PurchaseStatus {
  inProgress: boolean;
  lastError: string;
  ticketHashes?: string[];
  splitTxHash?: string;
}

export const getPurchaseStatus = async (): Promise<PurchaseStatus> => {
  const response = await api.get<PurchaseStatus>('/wallet/staking/purchase/status');
  return response.data;
};

// Streams progress/result events for a background (mixed) ticket purchase.
// Mirrors subscribeAutobuyerEvents.
export const subscribePurchaseEvents = (
  onEvent: (e: PurchaseEvent) => void,
  opts?: SubscribeOpts,
): (() => void) => subscribeJSON<PurchaseEvent>('/api/wallet/staking/purchase/events', onEvent, opts);

export type TicketLifecycleStatus =
  | 'UNKNOWN'
  | 'UNMINED'
  | 'IMMATURE'
  | 'LIVE'
  | 'VOTED'
  | 'MISSED'
  | 'EXPIRED'
  | 'REVOKED';

export type TicketFeeStatus = '' | 'UNPAID' | 'PAID' | 'ERRORED' | 'CONFIRMED';

export interface TicketRecord {
  hash: string;
  status: TicketLifecycleStatus;
  feeStatus: TicketFeeStatus;
  vspHost: string;
  blockHeight: number;
  blockTime: number;
  ticketPrice: number;
  spenderHash: string;
  spenderHeight: number;
  spenderTime: number;
  reward: number;
  blocksUntilMature: number;
}

export const listTickets = async (): Promise<TicketRecord[]> => {
  const response = await api.get<TicketRecord[]>('/wallet/staking/tickets');
  return response.data ?? [];
};

export interface SyncFailedVSPTicketsRequest {
  vspHost: string;
  vspPubkey: string;
  account: number;
  changeAccount: number;
  passphrase: string;
}

export interface VSPFeeStatusCounts {
  unpaid: number;
  paid: number;
  errored: number;
  confirmed: number;
}

export interface SyncFailedVSPTicketsResponse {
  vspHost: string;
  before: VSPFeeStatusCounts;
  after: VSPFeeStatusCounts;
}

// The sync runs against the VSP server-side with a 120s context, well past the
// 25s default client timeout, so allow more time for this one call.
export const syncFailedVSPTickets = async (
  req: SyncFailedVSPTicketsRequest,
): Promise<SyncFailedVSPTicketsResponse> => {
  const response = await api.post<SyncFailedVSPTicketsResponse>(
    '/wallet/staking/sync-failed-vsp-tickets',
    req,
    { timeout: 125000 },
  );
  return response.data;
};

// Re-associates untracked tickets with a VSP. Runs server-side with a 120s
// context, so allow more time than the 25s default like the sync call above.
export const processUnmanagedVSPTickets = async (
  req: SyncFailedVSPTicketsRequest,
): Promise<SyncFailedVSPTicketsResponse> => {
  const response = await api.post<SyncFailedVSPTicketsResponse>(
    '/wallet/staking/process-unmanaged-vsp-tickets',
    req,
    { timeout: 125000 },
  );
  return response.data;
};

export interface AutobuyerSettings {
  account: number;
  vspHost: string;
  vspPubkey: string;
  balanceToMaintain: number;
}

export interface AutobuyerEvent {
  timestamp: string;
  level: 'info' | 'warn' | 'error';
  message: string;
}

export interface AutobuyerStatus {
  running: boolean;
  lastError: string;
  settings: AutobuyerSettings | null;
}

export const getAutobuyerStatus = async (): Promise<AutobuyerStatus> => {
  const response = await api.get<AutobuyerStatus>('/wallet/staking/autobuyer/status');
  return response.data;
};

export const getAutobuyerSettings = async (): Promise<AutobuyerSettings | null> => {
  const response = await api.get<AutobuyerSettings | null>('/wallet/staking/autobuyer/settings');
  return response.data;
};

export const saveAutobuyerSettings = async (s: AutobuyerSettings): Promise<void> => {
  await api.post('/wallet/staking/autobuyer/settings', s);
};

export const startAutobuyer = async (req: AutobuyerSettings & { passphrase: string }): Promise<void> => {
  await api.post('/wallet/staking/autobuyer/start', req);
};

export const stopAutobuyer = async (): Promise<void> => {
  await api.post('/wallet/staking/autobuyer/stop');
};

export interface WalletSettings {
  gapLimit: number;
  currencyDisplay?: string;
}

export interface ExternalRequestSettings {
  vspListing: boolean;
  politeia: boolean;
  brseeder: boolean;
  exchangeRates: boolean;
}

// Daemons a saved exchange-rates change could not be applied to yet.
export interface SaveSettingsResult {
  notApplied: string[];
}

// GlobalSettings is read whole; a save may name only what it changes.
export interface GlobalSettings {
  externalRequests?: ExternalRequestSettings;
  decredPulseBotUrl?: string;
}

export interface SettingsEnvelope {
  wallet?: WalletSettings;
  global?: GlobalSettings;
}

export const getSettings = async (): Promise<SettingsEnvelope> => {
  const response = await api.get<SettingsEnvelope>('/wallet/settings');
  return response.data;
};

export const saveSettings = async (e: SettingsEnvelope): Promise<SaveSettingsResult> => {
  const { data } = await api.post<SaveSettingsResult>('/wallet/settings', e);
  return { notApplied: data?.notApplied ?? [] };
};

export const changePassphrase = async (
  oldPassphrase: string,
  newPassphrase: string,
  dexAppPass?: string
): Promise<void> => {
  await api.post('/wallet/settings/change-passphrase', {
    oldPassphrase,
    newPassphrase,
    dexAppPass: dexAppPass || undefined,
  });
};

export type LogComponent =
  | 'dcrd'
  | 'dcrwallet'
  | 'dcrlnd'
  | 'brclientd'
  | 'dcrdex'
  | 'tor'
  | 'dcrpulse';

export interface LogTail {
  component: LogComponent;
  lines: string[];
}

export const getLogs = async (component: LogComponent, lines = 500): Promise<LogTail> => {
  const response = await api.get<LogTail>(
    `/wallet/settings/logs?component=${component}&lines=${lines}`,
  );
  return response.data;
};

export const discoverAddresses = async (gapLimit?: number): Promise<void> => {
  await api.post(
    '/wallet/settings/discover-addresses',
    { gapLimit },
    { timeout: 10 * 60 * 1000 },
  );
};

export const subscribeAutobuyerEvents = (
  onEvent: (e: AutobuyerEvent) => void,
  opts?: SubscribeOpts,
): (() => void) => subscribeJSON<AutobuyerEvent>('/api/wallet/staking/autobuyer/events', onEvent, opts);

// ---- Governance ----------------------------------------------------------

export interface AgendaChoice {
  id: string;
  description: string;
  isAbstain: boolean;
  isNo: boolean;
  // Tally for this choice. Only filled while the agenda is 'started';
  // progress is a 0..1 fraction of votes cast, not a percentage.
  count: number;
  progress: number;
}

export interface Agenda {
  id: string;
  description: string;
  status: string;
  // The stake version this agenda belongs to, and the blocks it was voted
  // over. The heights are zero when they cannot be derived.
  voteVersion: number;
  voteStartHeight: number;
  voteEndHeight: number;
  // Unix seconds: when voting may begin and when the attempt expires.
  startTime: number;
  expireTime: number;
  // Block height at which the agenda entered its current state.
  since: number;
  // 0..1 fraction, only filled while the agenda is 'started'.
  quorumProgress: number;
  choices: AgendaChoice[];
  currentChoice: string;
}

// quorum, totalVotes and the window describe the rule-change interval around
// the current tip, not any agenda's historic vote, so they only mean something
// while voteInProgress is true.
export interface AgendaVotes {
  agendaId: string;
  voteVersion: number;
  voteStartHeight: number;
  voteEndHeight: number;
  yes: number;
  no: number;
  abstain: number;
  totalVotes: number;
  unmatched: number;
  // approvalRating is yes over non-abstain votes, the figure consensus judges.
  // yesShare is yes over every vote cast. Both are already percentages.
  approvalRating: number;
  yesShare: number;
  quorum: number;
  quorumMet: boolean;
  complete: boolean;
}

export interface ConsensusVoteInfo {
  currentVoteVersion: number;
  voteInProgress: boolean;
  quorum: number;
  totalVotes: number;
  currentHeight: number;
  windowStartHeight: number;
  windowEndHeight: number;
  agendas: Agenda[];
  // Built without dcrd (SPV mode): agendas and choices, no status or tally.
  progressUnavailable?: boolean;
}

export interface TreasuryKeyPolicy {
  key: string;
  policy: string;
}

export interface TSpendPolicyEntry {
  hash: string;
  policy: string;
}

export interface Proposal {
  token: string;
  name: string;
  username: string;
  status: string;
  voteStatus: string;
  voteCounts: Record<string, number>;
  totalVotes: number;
  quorumMin: number;
  eligibleTickets: number;
  endBlock: number;
  blocksLeft: number;
  currentChoice: string;
  votedTicketCount: number;
  // archived is a proposal kept, signature-verified, on the dashboard.
  archived?: boolean;
}

export interface ProposalVoteOption {
  id: string;
  bit: number;
}

// ProposalComment is one Politeia comment. parentID is 0 for a top-level
// comment, otherwise the commentID of the comment it replies to. Deleted
// comments carry no text, only the admin deletion reason.
export interface ProposalComment {
  commentID: number;
  parentID: number;
  username: string;
  comment: string;
  commentHtml?: string;
  createdAt: number;
  upvotes: number;
  downvotes: number;
  deleted: boolean;
  reason?: string;
}

export interface ProposalDetail extends Proposal {
  description: string;
  descriptionHtml?: string;
  submittedAt: number;
  voteOptions: ProposalVoteOption[];
  comments?: ProposalComment[];
  verification?: ProposalVerification;
  // verifyError says why a finished proposal was not archived.
  verifyError?: string;
}

// ProposalVerification says which parts of an archived proposal carry verified
// signatures. A migrated proposal moved off Politeia's old backend in 2021 and
// keeps only its server-signed text.
export interface ProposalVerification {
  serverKey: string;
  authorKey?: string;
  // authorKeyBound: the author key also made a receipted vote authorization.
  authorKeyBound: boolean;
  migrated: boolean;
  legacyToken?: string;
  comments: number;
  commentsLeftOut: number;
  authorized: boolean;
  voteStartKey?: string;
  billingStatus?: string;
  source: 'snapshot' | 'refresh' | 'import';
  archivedAt: number;
  voteCheck?: ProposalVoteCheck;
}

// ProposalVoteCheck is the dashboard's own check of a proposal's ballots.
export interface ProposalVoteCheck {
  ballots: number;
  counted: number;
  counts: Record<string, number>;
  tallyMatches: boolean;
  problems?: { ticket: string; problem: string }[];
  checkedAt: number;
}

export interface ProposalVoteCheckProgress {
  running: boolean;
  done: number;
  total: number;
  error?: string;
}

// startProposalVoteCheck starts checking an archived proposal's ballots in the
// background; getProposalVoteCheck reports how far it got.
export const startProposalVoteCheck = async (token: string): Promise<ProposalVoteCheckProgress> => {
  const response = await api.post<ProposalVoteCheckProgress>(
    `/wallet/governance/proposals/${encodeURIComponent(token)}/verify-votes`,
  );
  return response.data;
};

export const getProposalVoteCheck = async (token: string): Promise<ProposalVoteCheckProgress> => {
  const response = await api.get<ProposalVoteCheckProgress>(
    `/wallet/governance/proposals/${encodeURIComponent(token)}/verify-votes`,
  );
  return response.data;
};

// downloadProposalVotes fetches the checked ballots as politeiaverify's votes
// bundle.
export const downloadProposalVotes = async (token: string) => {
  return api.get(`/wallet/governance/proposals/${encodeURIComponent(token)}/votes`, {
    responseType: 'blob',
    timeout: 300000,
  });
};

export interface CastVoteResult {
  cast: number;
  skipped: number;
  errors?: string[];
}

export const getAgendas = async (): Promise<ConsensusVoteInfo | null> => {
  const response = await api.get<ConsensusVoteInfo>('/wallet/governance/agendas');
  return response.data ?? null;
};

export const getAgendaVotes = async (agendaID: string): Promise<AgendaVotes> => {
  const response = await api.get<AgendaVotes>(
    `/wallet/governance/agendas/${encodeURIComponent(agendaID)}/votes`,
  );
  return response.data;
};

// VSPSyncSummary reports how a saved policy change propagated to the VSPs
// holding this wallet's tickets. A failed host keeps voting the old policy.
export interface VSPSyncSummary {
  vspHosts: number;
  vspFailed?: { host: string; error: string }[];
}

export const setAgendaChoice = async (
  agendaID: string,
  choiceID: string,
  passphrase: string,
): Promise<VSPSyncSummary> => {
  const response = await api.post<VSPSyncSummary>('/wallet/governance/agendas/set', {
    agendaID,
    choiceID,
    passphrase,
  });
  return response.data;
};

export const getTreasuryKeyPolicies = async (): Promise<TreasuryKeyPolicy[]> => {
  const response = await api.get<TreasuryKeyPolicy[]>('/wallet/governance/treasury/keys');
  return response.data ?? [];
};

export const setTreasuryKeyPolicy = async (
  key: string,
  policy: string,
  passphrase: string,
): Promise<VSPSyncSummary> => {
  const response = await api.post<VSPSyncSummary>('/wallet/governance/treasury/keys/set', {
    key,
    policy,
    passphrase,
  });
  return response.data;
};

export const getTSpendPolicies = async (): Promise<TSpendPolicyEntry[]> => {
  const response = await api.get<TSpendPolicyEntry[]>('/wallet/governance/treasury/tspends');
  return response.data ?? [];
};

export const setTSpendPolicy = async (
  hash: string,
  policy: string,
  passphrase: string,
): Promise<VSPSyncSummary> => {
  const response = await api.post<VSPSyncSummary>('/wallet/governance/treasury/tspends/set', {
    hash,
    policy,
    passphrase,
  });
  return response.data;
};

// ProposalsResponse is the proposals list envelope: the cached list plus the
// last successful fetch time and when a manual refresh is next allowed (both
// unix seconds; 0 when never fetched).
export interface ProposalsResponse {
  proposals: Proposal[];
  fetchedAt: number;
  refreshAvailableAt: number;
  hasMore: boolean;
  // offline is set when Politeia could not be asked and the list holds
  // archived proposals only.
  offline?: 'disabled' | 'unreachable';
}

// getProposals returns the cached proposals envelope. The backend caches the
// list indefinitely and auto-fetches once when empty; a cold fetch can take up
// to ~1 min, so allow more than the default client timeout.
export const getProposals = async (status: string): Promise<ProposalsResponse> => {
  const response = await api.get<ProposalsResponse>('/wallet/governance/proposals', {
    params: { status },
    timeout: 65 * 1000,
  });
  return response.data;
};

// refreshProposals forces a backend re-fetch from Politeia. Throws on 429 while
// the 8h cooldown is active; the error response body carries the envelope so
// callers can re-sync the countdown.
export const refreshProposals = async (status: string): Promise<ProposalsResponse> => {
  const response = await api.post<ProposalsResponse>(
    '/wallet/governance/proposals/refresh',
    undefined,
    { params: { status }, timeout: 65 * 1000 },
  );
  return response.data;
};

export interface PoliteiaArchiveImportResult {
  imported: number;
  kept: number;
  refused?: { token: string; reason: string }[];
}

// getPoliteiaArchive reports how many proposals the archive holds.
export const getPoliteiaArchive = async (): Promise<{ proposals: number }> => {
  const response = await api.get<{ proposals: number }>('/wallet/governance/archive');
  return response.data;
};

// exportPoliteiaArchive downloads every archived proposal as one JSON file.
export const exportPoliteiaArchive = async () => {
  return api.get('/wallet/governance/archive/export', { responseType: 'blob', timeout: 300000 });
};

// importPoliteiaArchive sends an exported archive file as is; the backend
// verifies each proposal before storing it.
export const importPoliteiaArchive = async (file: File): Promise<PoliteiaArchiveImportResult> => {
  const response = await api.post<PoliteiaArchiveImportResult>(
    '/wallet/governance/archive/import',
    file,
    { headers: { 'Content-Type': 'application/json' }, timeout: 300000 },
  );
  return response.data;
};

// loadMoreProposals appends the next Politeia inventory page for each of the
// bucket's vote statuses; the reply carries the full merged list.
export const loadMoreProposals = async (status: string): Promise<ProposalsResponse> => {
  const response = await api.post<ProposalsResponse>(
    '/wallet/governance/proposals/load-more',
    undefined,
    { params: { status }, timeout: 65 * 1000 },
  );
  return response.data;
};

// ProposalDetailResponse is the proposal-detail envelope: the cached record
// plus the last successful fetch time and when a manual refresh is next allowed
// (both unix seconds; 0 when never fetched).
export interface ProposalDetailResponse {
  detail: ProposalDetail;
  fetchedAt: number;
  refreshAvailableAt: number;
}

// getProposalDetail returns the cached detail envelope. Cached indefinitely per
// token and auto-fetched once; a cold fetch can take a while, so allow more
// than the default client timeout.
export const getProposalDetail = async (token: string): Promise<ProposalDetailResponse> => {
  const response = await api.get<ProposalDetailResponse>(
    `/wallet/governance/proposals/${encodeURIComponent(token)}`,
    { timeout: 65 * 1000 },
  );
  return response.data;
};

// refreshProposalDetail forces a backend re-fetch of one proposal. Throws on
// 429 while the 8h cooldown is active; the error response body carries the
// envelope so callers can re-sync the countdown.
export const refreshProposalDetail = async (token: string): Promise<ProposalDetailResponse> => {
  const response = await api.post<ProposalDetailResponse>(
    `/wallet/governance/proposals/${encodeURIComponent(token)}/refresh`,
    undefined,
    { timeout: 65 * 1000 },
  );
  return response.data;
};

// VoteEligibility is what the vote modal needs when the user opens it: how many
// of the proposal's eligible tickets the wallet owns, the vote options, and
// whether the wallet already voted. Computed on demand (the heavy eligible-
// ticket snapshot work runs only here, not on a plain detail view).
export interface VoteEligibility {
  ownedEligibleCount: number;
  eligibleTickets: number;
  voteOptions: ProposalVoteOption[];
  alreadyVoted: boolean;
  currentChoice: string;
  votedTicketCount: number;
}

// getVoteEligibility triggers the on-demand eligibility computation for a
// proposal. Returns instantly when a local vote record already exists; the
// heavy path (snapshot + committed-ticket intersection + recorded-vote
// reconciliation) can take a while, so allow more than the default timeout.
export const getVoteEligibility = async (token: string): Promise<VoteEligibility> => {
  const response = await api.post<VoteEligibility>(
    `/wallet/governance/proposals/${encodeURIComponent(token)}/vote-eligibility`,
    undefined,
    { timeout: 65 * 1000 },
  );
  return response.data;
};

export const castPoliteiaVote = async (
  token: string,
  voteOption: string,
  passphrase: string,
): Promise<CastVoteResult> => {
  const response = await api.post<CastVoteResult>(
    '/wallet/governance/proposals/cast-vote',
    { token, voteOption, passphrase },
    { timeout: 2 * 60 * 1000 },
  );
  return response.data;
};

// ---- Vote trickle (politeiavoter-style spread-over-time voting) ----------

export interface VoteTrickleStatus {
  running: boolean;
  token?: string;
  proposalName?: string;
  voteOption?: string;
  total: number;
  cast: number;
  failed: number;
  pending: number;
  startedAt?: string;
  nextAt?: string;
  finishAt?: string;
  durationSecs?: number;
  lastError?: string;
}

export interface VoteTrickleEvent {
  timestamp: string;
  token?: string; // which proposal's run this event belongs to
  level: 'info' | 'warn' | 'error' | string;
  kind?: string; // scheduled | cast | failed | done
  message: string;
  ticket?: string;
}

// getVoteTrickleWorkers returns one status per proposal currently or recently
// trickling (several proposals can trickle at once).
export const getVoteTrickleWorkers = async (): Promise<VoteTrickleStatus[]> => {
  const response = await api.get<VoteTrickleStatus[] | null>(
    '/wallet/governance/votetrickle/status',
  );
  return response.data ?? [];
};

export const startVoteTrickle = async (req: {
  token: string;
  voteOption: string;
  durationSeconds: number;
  bunches?: number;
  passphrase: string;
}): Promise<void> => {
  // Signs every eligible ticket up front, so allow more than the default timeout.
  await api.post('/wallet/governance/votetrickle/start', req, { timeout: 2 * 60 * 1000 });
};

// stopVoteTrickle stops a running proposal's trickle or dismisses a finished one.
export const stopVoteTrickle = async (token: string): Promise<void> => {
  await api.post(`/wallet/governance/votetrickle/stop?token=${encodeURIComponent(token)}`);
};

export const subscribeVoteTrickleEvents = (
  onEvent: (e: VoteTrickleEvent) => void,
  opts?: SubscribeOpts,
): (() => void) => subscribeJSON<VoteTrickleEvent>('/api/wallet/governance/votetrickle/events', onEvent, opts);

// Alerts center. The summary is a dedicated lightweight endpoint (not part of
// /wallet/status, which fails while dcrd is down or in IBD, exactly when
// critical alerts fire).
export interface AlertsSummary {
  unread: number;
  active: number;
  severity: '' | 'info' | 'warning' | 'critical';
}

export interface AlertEntry {
  id: string;
  kind: 'event' | 'condition';
  category: string;
  severity: 'info' | 'warning' | 'critical';
  code: string;
  scope?: string;
  title: string;
  detail?: string;
  createdAt: string;
  read: boolean;
  active?: boolean;
  resolvedAt?: string;
}

export interface AlertsSettings {
  schema: number;
  disabled: string[];
}

export const getAlertsSummary = async (): Promise<AlertsSummary> => {
  const response = await api.get<AlertsSummary>('/alerts/summary');
  return response.data;
};

export const getAlerts = async (): Promise<AlertEntry[]> => {
  const response = await api.get<{ entries: AlertEntry[] }>('/alerts');
  return response.data.entries ?? [];
};

export const markAlertRead = async (id: string): Promise<void> => {
  await api.post(`/alerts/${id}/read`);
};

export const markAllAlertsRead = async (): Promise<void> => {
  await api.post('/alerts/read-all');
};

export const getAlertsSettings = async (): Promise<AlertsSettings> => {
  const response = await api.get<AlertsSettings>('/alerts/settings');
  return response.data;
};

export const saveAlertsSettings = async (settings: AlertsSettings): Promise<void> => {
  await api.post('/alerts/settings', settings);
};

// MCP (Model Context Protocol) agent access. The dashboard can expose its
// capabilities to AI agents over a separate streamable-HTTP listener. Agents
// authenticate with a named bearer token and start limited to the read-only
// "node" domain; the user grants further capability domains per agent here.
export interface MCPAgent {
  id: string;
  name: string;
  domains: string[];
  allowedIps: string[];
  lastDenied?: { ip: string; at: string };
  createdAt: string;
  blocked: boolean;
}

export interface MCPSession {
  agentId: string;
  name: string;
  firstSeen: string;
  lastSeen: string;
  remote: string;
}

// MCPGrant is an agent's account-scoped spend capability (DCR amounts; the
// wallet passphrase is held server-side and never returned).
export interface MCPGrant {
  accounts: number[];
  perTxDcr: number;
  dailyDcr: number;
  spentTodayDcr: number;
  remainingTodayDcr: number;
  allowlist: string[];
  expiry?: string;
  writeScopes: string[];
}

// MCPWriteScope is one grantable write/action capability, from the server's
// scope catalog. The grant editor renders these as a checklist.
export interface MCPWriteScope {
  key: string;
  label: string;
  domain: string;
  needsPass: boolean; // signs with the held wallet passphrase
  fund: boolean; // draws on the DCR spend budget (per-tx/daily caps)
  risk: boolean; // high blast-radius; shown with a warning
}

// MCPAuditEntry records one agent spend attempt for display.
export interface MCPAuditEntry {
  time: string;
  agentId: string;
  agent: string;
  tool: string;
  account: number;
  amountDcr: number;
  target?: string;
  result: string; // ok | unchanged | denied | error | blocked
  detail?: string;
}

export interface MCPSettings {
  enabled: boolean;
  bind: string;
  port: string;
  domains: string[];
  writeScopes: MCPWriteScope[];
  agents: MCPAgent[];
  sessions: MCPSession[];
  grants: Record<string, MCPGrant>;
  audit: MCPAuditEntry[];
  notify: MCPOversight;
  logging: MCPLogging;
  tls: MCPTLS;
}

// MCPCert is a listener's public TLS certificate. The fingerprint is the
// SHA-256 in openssl's colon-separated form.
export interface MCPCert {
  pem: string;
  fingerprint: string;
  notAfter: string;
  dnsNames: string[];
  ips: string[];
}

// MCPTLS is a listener's TLS switch, the names its certificate must cover
// besides localhost, and the certificate while TLS is on.
export interface MCPTLS {
  enabled: boolean;
  hosts: string[];
  cert?: MCPCert;
}

export interface MCPOversight {
  enabled: boolean;
  contact: string;
}

export interface MCPLogging {
  enabled: boolean;
}

export interface MCPGrantRequest {
  accounts: number[];
  perTxDcr: number;
  dailyDcr: number;
  allowlist: string[];
  expiryHours: number;
  passphrase: string;
  writeScopes: string[];
}

export const getMCPSettings = async (): Promise<MCPSettings> => {
  const response = await api.get<MCPSettings>('/settings/mcp');
  return response.data;
};

// setMCPEnabled starts or stops the MCP listener and returns its new live state.
export const setMCPEnabled = async (
  enabled: boolean,
): Promise<{ enabled: boolean; bind: string; port: string }> => {
  const response = await api.post('/settings/mcp/enable', { enabled });
  return response.data;
};

// setMCPTLS switches the MCP listener's TLS and sets the names its certificate
// covers; renew asks for a new certificate.
export const setMCPTLS = async (enabled: boolean, hosts: string[], renew = false): Promise<MCPTLS> => {
  const response = await api.post<MCPTLS>('/settings/mcp/tls', { enabled, hosts, renew });
  return response.data;
};

// createMCPToken mints a new agent identity. The returned token is shown to the
// user exactly once; only its hash is stored server-side.
export const createMCPToken = async (
  name: string,
): Promise<{ id: string; name: string; token: string }> => {
  const response = await api.post('/settings/mcp/tokens', { name });
  return response.data;
};

export const revokeMCPToken = async (id: string): Promise<void> => {
  await api.delete(`/settings/mcp/tokens/${encodeURIComponent(id)}`);
};

export const setMCPAgentDomains = async (id: string, domains: string[]): Promise<void> => {
  await api.post(`/settings/mcp/agents/${encodeURIComponent(id)}/domains`, { domains });
};

// setMCPAgentAllowedIPs replaces the source-IP allowlist enforced on an
// agent's connections (single IPs or CIDR ranges; empty = any address).
export const setMCPAgentAllowedIPs = async (id: string, ips: string[]): Promise<void> => {
  await api.post(`/settings/mcp/agents/${encodeURIComponent(id)}/ips`, { ips });
};

// setMCPGrant authorizes an agent to spend: the passphrase is verified and held
// server-side, never returned. Scoped to accounts with per-tx and daily caps.
export const setMCPGrant = async (id: string, req: MCPGrantRequest): Promise<void> => {
  await api.post(`/settings/mcp/agents/${encodeURIComponent(id)}/grant`, req);
};

export const revokeMCPGrant = async (id: string): Promise<void> => {
  await api.delete(`/settings/mcp/agents/${encodeURIComponent(id)}/grant`);
};

// unblockMCPAgent clears a tripwire block so the agent's token works again.
export const unblockMCPAgent = async (id: string): Promise<void> => {
  await api.post(`/settings/mcp/agents/${encodeURIComponent(id)}/unblock`);
};

// freezeAllMCPAgents is the kill-switch: it revokes every spend grant and blocks
// every agent token at once. Agents are restored individually via unblock + a
// fresh grant.
export const freezeAllMCPAgents = async (): Promise<void> => {
  await api.post('/settings/mcp/freeze-all');
};

// setMCPNotify configures the Bison Relay oversight loop: on/off plus the
// contact (hex peer UID) that receives approval requests and spend notices.
export const setMCPNotify = async (enabled: boolean, contact: string): Promise<void> => {
  await api.post('/settings/mcp/notify', { enabled, contact });
};

// setMCPLogging toggles agent-activity logging into the dcrpulse log file
// (viewable under Settings -> Logs).
export const setMCPLogging = async (enabled: boolean): Promise<void> => {
  await api.post('/settings/mcp/logging', { enabled });
};

// exportMCPAudit downloads the full persisted spend-audit trail as a JSON file.
export const exportMCPAudit = async (): Promise<void> => {
  const response = await api.get('/settings/mcp/audit/export', { responseType: 'blob' });
  downloadBlob(response.data as Blob, 'dcrpulse-mcp-audit.json');
};

export default api;

