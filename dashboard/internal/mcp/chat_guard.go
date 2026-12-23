// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"errors"
	"regexp"

	"dcrpulse/internal/rpc"
)

// bracketTagRE matches the opening of a Bison Relay bracket tag. Protocol
// frames and content tags share this shape, so the rule needs no protocol name
// and covers one that does not exist yet.
var bracketTagRE = regexp.MustCompile(`(?i)--[a-z0-9]+\[`)

var errAgentChatTag = errors.New("agent chat messages may not contain a --tag[ sequence: protocol frames and raw embed tags are refused; use the image and file offer tools")

// checkAgentChatText refuses agent text that carries a bracket tag anywhere,
// so an agent can neither speak a machine protocol under the operator's
// identity nor place a tag it built itself.
func checkAgentChatText(text string) error {
	if bracketTagRE.MatchString(text) {
		return denial{errAgentChatTag}
	}
	return nil
}

// The send functions behind the three doors; variables so tests can observe
// what an agent sends.
var (
	sendAgentPM       = rpc.BrclientdSendPM
	sendAgentGC       = rpc.BrclientdGCMessage
	sendAgentCallChat = rpc.BrclientdRTDTChat
)

// agentSendPM is the one way an agent tool sends a private message. agentText
// is what the agent wrote; body is what goes out, which may add a label or a
// tag built here.
func agentSendPM(ctx context.Context, uid, agentText, body string) error {
	if err := checkAgentChatText(agentText); err != nil {
		return err
	}
	return sendAgentPM(ctx, uid, body)
}

// agentSendGC is the one way an agent tool posts to a group chat.
func agentSendGC(ctx context.Context, gcid rpc.ShortIDHex, agentText, body string) error {
	if err := checkAgentChatText(agentText); err != nil {
		return err
	}
	return sendAgentGC(ctx, gcid, body, 0)
}

// agentSendCallChat is the one way an agent tool writes into a call's chat.
func agentSendCallChat(ctx context.Context, rv rpc.ShortIDHex, text string) error {
	if err := checkAgentChatText(text); err != nil {
		return err
	}
	return sendAgentCallChat(ctx, rv, text)
}
