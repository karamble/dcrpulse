// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package types

import "time"

// AgendaChoice is one option (yes / no / abstain) on a consensus agenda.
type AgendaChoice struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	IsAbstain   bool   `json:"isAbstain"`
	IsNo        bool   `json:"isNo"`
	// Count and Progress are the running tally for this choice. dcrd only
	// fills them while the agenda is "started"; they are zero otherwise.
	// Progress is a 0..1 fraction of the votes cast, not a percentage.
	Count    uint32  `json:"count"`
	Progress float64 `json:"progress"`
}

// Agenda is one consensus rule change vote.
type Agenda struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Status      string `json:"status"`
	// VoteVersion is the stake version this agenda belongs to. The same
	// agenda sits at different versions on different networks, so it is
	// carried rather than assumed.
	VoteVersion uint32 `json:"voteVersion"`
	// VoteStartHeight and VoteEndHeight bound the agenda's own voting
	// window, derived from Since. Zero when it cannot be derived.
	VoteStartHeight int64 `json:"voteStartHeight"`
	VoteEndHeight   int64 `json:"voteEndHeight"`
	// StartTime and ExpireTime are unix seconds: when voting on this agenda
	// may begin, and when the attempt expires.
	StartTime  int64 `json:"startTime"`
	ExpireTime int64 `json:"expireTime"`
	// Since is the block height at which the agenda entered its current
	// state, so a settled agenda can say when it activated or failed.
	Since int64 `json:"since"`
	// QuorumProgress is a 0..1 fraction, filled only while "started".
	QuorumProgress float64        `json:"quorumProgress"`
	Choices        []AgendaChoice `json:"choices"`
	CurrentChoice  string         `json:"currentChoice"`
}

// ConsensusVoteInfo is the agenda set for one stake version.
//
// Quorum, TotalVotes and the window describe the rule-change interval around
// the current tip, not any particular agenda's historic vote, so they only mean
// something while an agenda is actually being voted on. VoteInProgress says
// whether that is the case.
type ConsensusVoteInfo struct {
	CurrentVoteVersion uint32   `json:"currentVoteVersion"`
	VoteInProgress     bool     `json:"voteInProgress"`
	Quorum             uint32   `json:"quorum"`
	TotalVotes         uint32   `json:"totalVotes"`
	CurrentHeight      int64    `json:"currentHeight"`
	WindowStartHeight  int64    `json:"windowStartHeight"`
	WindowEndHeight    int64    `json:"windowEndHeight"`
	Agendas            []Agenda `json:"agendas"`
	// ProgressUnavailable marks a list built without dcrd (SPV mode): the
	// agendas and the wallet's choices, but no status, tally or window.
	ProgressUnavailable bool `json:"progressUnavailable,omitempty"`
}

// AgendaVotes is one agenda's tally over its own voting window, reconstructed
// from the vote bits recorded in those blocks. dcrd reports per-choice counts
// only while an agenda is being voted on, so this is the only way to show the
// result of a vote that has already settled.
type AgendaVotes struct {
	AgendaID        string `json:"agendaId"`
	VoteVersion     uint32 `json:"voteVersion"`
	VoteStartHeight int64  `json:"voteStartHeight"`
	VoteEndHeight   int64  `json:"voteEndHeight"`
	Yes             int64  `json:"yes"`
	No              int64  `json:"no"`
	Abstain         int64  `json:"abstain"`
	TotalVotes      int64  `json:"totalVotes"`
	// Unmatched counts votes whose bits match no declared choice. They are
	// included in Abstain, mirroring how dcrd's own reporting path treats
	// them, and surfaced separately so an unexpected value is visible.
	Unmatched int64 `json:"unmatched"`
	// ApprovalRating is yes as a percentage of non-abstain votes, the figure
	// consensus judges. YesShare is yes over every vote cast including
	// abstentions.
	ApprovalRating float64 `json:"approvalRating"`
	YesShare       float64 `json:"yesShare"`
	Quorum         int64   `json:"quorum"`
	QuorumMet      bool    `json:"quorumMet"`
	// Complete is false while the window is still open, so the tally is a
	// running total rather than a final result.
	Complete bool `json:"complete"`
}

// VSPSyncFailure names one VSP the wallet's new policy could not be pushed to.
type VSPSyncFailure struct {
	Host  string `json:"host"`
	Error string `json:"error"`
}

// VSPSyncSummary reports how a policy change propagated to the VSPs holding
// this wallet's tickets. The local policy is already saved by the time this is
// built; a failure here means one VSP keeps voting the old policy.
type VSPSyncSummary struct {
	Hosts  int              `json:"vspHosts"`
	Failed []VSPSyncFailure `json:"vspFailed,omitempty"`
}

// SetAgendaChoiceRequest is the body for the agenda set endpoint.
type SetAgendaChoiceRequest struct {
	AgendaID   string `json:"agendaID"`
	ChoiceID   string `json:"choiceID"`
	Passphrase string `json:"passphrase"`
}

// TreasuryKeyPolicy is one wallet-wide policy for a Politeia treasury key.
type TreasuryKeyPolicy struct {
	Key    string `json:"key"`
	Policy string `json:"policy"`
}

// SetTreasuryKeyPolicyRequest is the body for the treasury-key set endpoint.
type SetTreasuryKeyPolicyRequest struct {
	Key        string `json:"key"`
	Policy     string `json:"policy"`
	Passphrase string `json:"passphrase"`
}

// TSpendPolicy is one wallet-wide policy for a specific TSpend hash.
type TSpendPolicy struct {
	Hash   string `json:"hash"`
	Policy string `json:"policy"`
}

// SetTSpendPolicyRequest is the body for the TSpend set endpoint.
type SetTSpendPolicyRequest struct {
	Hash       string `json:"hash"`
	Policy     string `json:"policy"`
	Passphrase string `json:"passphrase"`
}

// Proposal is the list-view shape for a Politeia proposal.
type Proposal struct {
	Token            string           `json:"token"`
	Name             string           `json:"name"`
	Username         string           `json:"username"`
	Status           string           `json:"status"`
	VoteStatus       string           `json:"voteStatus"`
	VoteCounts       map[string]int64 `json:"voteCounts"`
	TotalVotes       int64            `json:"totalVotes"`
	QuorumMin        int64            `json:"quorumMin"`
	EligibleTickets  int64            `json:"eligibleTickets"`
	EndBlock         int64            `json:"endBlock"`
	BlocksLeft       int64            `json:"blocksLeft"`
	CurrentChoice    string           `json:"currentChoice"`
	VotedTicketCount int              `json:"votedTicketCount"`
	// Archived is a proposal kept, signature-verified, on the dashboard.
	Archived bool `json:"archived,omitempty"`
}

// ProposalVoteOption mirrors Politeia's vote option definition.
type ProposalVoteOption struct {
	ID  string `json:"id"`
	Bit uint32 `json:"bit"`
}

// ProposalComment is one comment on a Politeia proposal. ParentID is 0 for a
// top-level comment, otherwise the CommentID of the comment it replies to.
// Deleted comments have their text removed by Politeia; Reason holds the
// admin-supplied deletion reason.
type ProposalComment struct {
	CommentID   uint32 `json:"commentID"`
	ParentID    uint32 `json:"parentID"`
	Username    string `json:"username"`
	Comment     string `json:"comment"`
	CommentHTML string `json:"commentHtml"`
	CreatedAt   int64  `json:"createdAt"`
	Upvotes     int64  `json:"upvotes"`
	Downvotes   int64  `json:"downvotes"`
	Deleted     bool   `json:"deleted"`
	Reason      string `json:"reason,omitempty"`
}

// ProposalDetail is the full per-token Politeia record + vote data.
// EligibleTickets is inherited from the embedded Proposal field.
type ProposalDetail struct {
	Proposal
	Description     string               `json:"description"`
	DescriptionHTML string               `json:"descriptionHtml"`
	SubmittedAt     int64                `json:"submittedAt"`
	VoteOptions     []ProposalVoteOption `json:"voteOptions"`
	Comments        []ProposalComment    `json:"comments"`
	// Verification is set for an archived proposal.
	Verification *ProposalVerification `json:"verification,omitempty"`
	// VerifyError says why a finished proposal fetched from Politeia was
	// not archived: its signatures did not verify.
	VerifyError string `json:"verifyError,omitempty"`
}

// ProposalVerification says which parts of an archived proposal carry
// verified signatures. The rest is reported by Politeia and signed by
// nobody: the vote summary, statuses, dates and comment vote counts.
type ProposalVerification struct {
	// ServerKey signed the text, each comment's receipt and the vote start.
	ServerKey string `json:"serverKey"`
	// AuthorKey signed the text; empty for a migrated proposal.
	AuthorKey string `json:"authorKey,omitempty"`
	// AuthorKeyBound reports that AuthorKey also made a vote authorization
	// the server receipted, which Politeia takes only from the record author.
	AuthorKeyBound bool `json:"authorKeyBound"`
	// Migrated proposals were moved off Politeia's old backend in 2021,
	// which blanked their author signature, comments and vote records.
	Migrated        bool   `json:"migrated"`
	LegacyToken     string `json:"legacyToken,omitempty"`
	Comments        int    `json:"comments"`
	CommentsLeftOut int    `json:"commentsLeftOut"`
	Authorized      bool   `json:"authorized"`
	VoteStartKey    string `json:"voteStartKey,omitempty"`
	BillingStatus   string `json:"billingStatus,omitempty"`
	// Source is where the archived copy came from: snapshot, refresh or import.
	Source     string `json:"source"`
	ArchivedAt int64  `json:"archivedAt"`
	// VoteCheck is this dashboard's last check of the ballots.
	VoteCheck *ProposalVoteCheck `json:"voteCheck,omitempty"`
}

// ProposalVoteCheck is the outcome of checking a proposal's ballots against
// their signatures, Politeia's receipts, the eligible tickets and each
// ticket's commitment address on this node.
type ProposalVoteCheck struct {
	Ballots      int                     `json:"ballots"`
	Counted      int                     `json:"counted"`
	Counts       map[string]int64        `json:"counts"`
	TallyMatches bool                    `json:"tallyMatches"`
	Problems     []ProposalBallotProblem `json:"problems,omitempty"`
	CheckedAt    int64                   `json:"checkedAt"`
}

// ProposalBallotProblem is a ballot the check did not count, and why.
type ProposalBallotProblem struct {
	Ticket  string `json:"ticket"`
	Problem string `json:"problem"`
}

// ProposalVoteCheckProgress is the state of a running or finished vote check.
type ProposalVoteCheckProgress struct {
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Error   string `json:"error,omitempty"`
}

// VoteEligibility is what the vote modal needs when the user opens it: how many
// of the proposal's eligible tickets the wallet owns, the available vote
// options, and whether the wallet has already voted (and with what choice).
// Computed on demand by PrepareProposalVote.
type VoteEligibility struct {
	OwnedEligibleCount int                  `json:"ownedEligibleCount"`
	EligibleTickets    int64                `json:"eligibleTickets"`
	VoteOptions        []ProposalVoteOption `json:"voteOptions"`
	AlreadyVoted       bool                 `json:"alreadyVoted"`
	CurrentChoice      string               `json:"currentChoice"`
	VotedTicketCount   int                  `json:"votedTicketCount"`
}

// CastPoliteiaVoteRequest is the body for the cast-vote endpoint.
type CastPoliteiaVoteRequest struct {
	Token      string `json:"token"`
	VoteOption string `json:"voteOption"`
	Passphrase string `json:"passphrase"`
}

// CastPoliteiaVoteResult summarises a cast attempt.
type CastPoliteiaVoteResult struct {
	Cast    int      `json:"cast"`
	Skipped int      `json:"skipped"`
	Errors  []string `json:"errors,omitempty"`
}

// ProposalsResponse is the envelope for the proposals list endpoint: the
// cached list plus the last successful fetch time and when a manual refresh
// is next allowed (both unix seconds; 0 when never fetched).
type ProposalsResponse struct {
	Proposals          []Proposal `json:"proposals"`
	FetchedAt          int64      `json:"fetchedAt"`
	RefreshAvailableAt int64      `json:"refreshAvailableAt"`
	HasMore            bool       `json:"hasMore"`
	// Offline is "disabled" or "unreachable" when Politeia could not be
	// asked and the list holds archived proposals only.
	Offline string `json:"offline,omitempty"`
}

// ProposalDetailResponse is the envelope for the proposal-detail endpoint: the
// cached record plus the last successful fetch time and when a manual refresh
// is next allowed (both unix seconds; 0 when never fetched).
type ProposalDetailResponse struct {
	Detail             *ProposalDetail `json:"detail"`
	FetchedAt          int64           `json:"fetchedAt"`
	RefreshAvailableAt int64           `json:"refreshAvailableAt"`
}

// VoteTrickleEvent is one live activity line from the vote-trickle worker, which
// submits a proposal's signed votes spread out over time (a port of upstream
// politeiavoter's "trickle"). Token identifies which proposal's run it belongs to
// (several can trickle at once). Level is info/warn/error; Kind groups events for
// the UI (scheduled / cast / failed / done).
type VoteTrickleEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Token     string    `json:"token,omitempty"`
	Level     string    `json:"level"`
	Kind      string    `json:"kind,omitempty"`
	Message   string    `json:"message"`
	Ticket    string    `json:"ticket,omitempty"`
}

// VoteTrickleStatus is the vote-trickle worker's live status snapshot.
type VoteTrickleStatus struct {
	Running      bool      `json:"running"`
	Token        string    `json:"token,omitempty"`
	ProposalName string    `json:"proposalName,omitempty"`
	VoteOption   string    `json:"voteOption,omitempty"`
	Total        int       `json:"total"`
	Cast         int       `json:"cast"`
	Failed       int       `json:"failed"`
	Pending      int       `json:"pending"`
	StartedAt    time.Time `json:"startedAt"`
	NextAt       time.Time `json:"nextAt"`
	FinishAt     time.Time `json:"finishAt"`
	DurationSecs int64     `json:"durationSecs,omitempty"`
	LastError    string    `json:"lastError,omitempty"`
}
