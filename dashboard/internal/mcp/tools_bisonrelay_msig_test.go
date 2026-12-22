// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/msig"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBRSendMessageBlocksMsigEnvelopes(t *testing.T) {
	withOversight(t, overseer)
	withContacts(t,
		contactEntry(overseer, "phone", "", ""),
		contactEntry(bystander, "cosigner", "", ""),
	)

	var sent []string
	prevSend := sendAgentPM
	sendAgentPM = func(_ context.Context, _ string, msg string) error {
		sent = append(sent, msg)
		return nil
	}
	t.Cleanup(func() { sendAgentPM = prevSend })

	const agentID = "br-msig-block"
	grants.set(agentID, GrantSpec{WriteScopes: []string{scopeBR}}, time.Now())
	t.Cleanup(func() { grants.revoke(agentID) })
	cs := connectTo(t, testAgent(agentID, "br-agent", map[string]bool{"bisonrelay": true}))

	env, err := msig.Encode([]byte(`{"t":"abort","w":"addr","tx":"abc"}`), "0123456789abcdef", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		msg  string
	}{
		{name: "valid msig envelope", msg: env},
		{name: "leading whitespace msig envelope", msg: "  \n" + env},
		{name: "raw msig prefix", msg: "--msig[v=2,mid=abcd,exp=9999999999]--e30="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = nil
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
				Name:      "br_send_message",
				Arguments: map[string]any{"uid": bystander, "message": tc.msg},
			})
			if err != nil {
				t.Fatalf("transport error: %v", err)
			}
			if !res.IsError {
				t.Fatalf("br_send_message allowed msig frame: %s", resultText(res))
			}
			if len(sent) != 0 {
				t.Fatalf("sendAgentPM was called with %q despite denial", sent[0])
			}
		})
	}

	t.Run("br_send_message_image blocks msig caption", func(t *testing.T) {
		outbox := t.TempDir()
		t.Setenv("MCP_AGENT_OUTBOX_DIR", outbox)
		if err := os.WriteFile(filepath.Join(outbox, "pic.png"), []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o600); err != nil {
			t.Fatal(err)
		}
		sent = nil
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "br_send_message_image",
			Arguments: map[string]any{"uid": bystander, "path": "pic.png", "message": env},
		})
		if err != nil {
			t.Fatalf("transport error: %v", err)
		}
		if !res.IsError || len(sent) != 0 {
			t.Fatalf("br_send_message_image allowed msig caption: isErr=%v sent=%d body=%s", res.IsError, len(sent), resultText(res))
		}
	})

	t.Run("ordinary message still succeeds", func(t *testing.T) {
		sent = nil
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "br_send_message",
			Arguments: map[string]any{"uid": bystander, "message": "hello cosigner"},
		})
		if err != nil || res.IsError {
			t.Fatalf("ordinary br_send_message failed: err=%v body=%s", err, resultText(res))
		}
		if len(sent) != 1 || !strings.Contains(sent[0], "hello cosigner") {
			t.Fatalf("sent = %v, want [hello cosigner]", sent)
		}
	})
}
