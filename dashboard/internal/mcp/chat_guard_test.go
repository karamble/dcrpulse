// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/rpc"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// One frame of each protocol Bison Relay carries as chat, written out here so
// the rule is tested against the wire forms without importing their packages.
var protocolFrames = map[string]string{
	"shared wallet": "--msig[v=1,mid=0011223344556677,exp=1700000000]--aGVsbG8=",
	"mcp bridge":    "--mcp[v=1,id=0011223344556677,seq=1/1]--eyJqc29ucnBjIjoiMi4wIn0=",
	"game":          "--gaming[v=2,game=poker,gv=1,sid=0123456789abcdef,mid=5736684151c34f0a17823de6822769dfafeb3170477c2079dec9d72e35aa5c5f,seq=1/1,exp=1700000000]--aGVsbG8=",
	"not invented":  "--zz9[x=1]--AAAA",
}

func TestCheckAgentChatText(t *testing.T) {
	refused := map[string]string{
		"upper case":      "--MSIG[v=1]--AAAA",
		"leading space":   "  \n\t--msig[v=1]--AAAA",
		"on a later line": "hello\n--gaming[v=2]--AAAA",
		"mid line":        "see --mcp[v=1]--AAAA here",
		"raw embed":       "--embed[name=a.png,type=image/png,data=AAAA]--",
		"raw download":    "--download[nick=bob,name=a.zip]--",
		"offer by hand":   "take it\n--embed[download=" + strings.Repeat("ab", 32) + "]--",
	}
	for name, frame := range protocolFrames {
		refused[name] = frame
	}
	for name, text := range refused {
		err := checkAgentChatText(text)
		if err == nil || !errors.As(err, &denial{}) {
			t.Errorf("%s: %v, want a denial", name, err)
		}
	}
	for name, text := range map[string]string{
		"empty":          "",
		"plain":          "hello cosigner, the payout is ready",
		"flag":           "run it with --verbose and --count=3",
		"dashes apart":   "-- [note] this is fine",
		"bracket alone":  "see [1] and [2]--done",
		"dash then word": "--msig is the shared wallet tag",
	} {
		if err := checkAgentChatText(text); err != nil {
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}

// chatSends records what leaves through each of the three send functions.
type chatSends struct{ pm, gc, call []string }

func captureChatSends(t *testing.T) *chatSends {
	t.Helper()
	s := &chatSends{}
	prevPM, prevGC, prevCall := sendAgentPM, sendAgentGC, sendAgentCallChat
	sendAgentPM = func(_ context.Context, _ string, msg string) error { s.pm = append(s.pm, msg); return nil }
	sendAgentGC = func(_ context.Context, _ rpc.ShortIDHex, msg string, _ int) error {
		s.gc = append(s.gc, msg)
		return nil
	}
	sendAgentCallChat = func(_ context.Context, _ rpc.ShortIDHex, msg string) error { s.call = append(s.call, msg); return nil }
	t.Cleanup(func() { sendAgentPM, sendAgentGC, sendAgentCallChat = prevPM, prevGC, prevCall })
	return s
}

func (s *chatSends) total() int { return len(s.pm) + len(s.gc) + len(s.call) }

const testGC = "cccc2222cccc2222cccc2222cccc2222cccc2222cccc2222cccc2222cccc2222"

func chatAgent(t *testing.T, id string) *mcp.ClientSession {
	t.Helper()
	withOversight(t, overseer)
	withContacts(t,
		contactEntry(overseer, "phone", "", ""),
		contactEntry(bystander, "cosigner", "", ""),
	)
	useTempAuditFile(t)
	grants.set(id, GrantSpec{WriteScopes: []string{scopeBR}}, time.Now())
	t.Cleanup(func() { grants.revoke(id) })
	outbox := t.TempDir()
	t.Setenv("MCP_AGENT_OUTBOX_DIR", outbox)
	if err := os.WriteFile(filepath.Join(outbox, "pic.png"), []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o600); err != nil {
		t.Fatal(err)
	}
	return connectTo(t, testAgent(id, "chat-agent", map[string]bool{"bisonrelay": true}))
}

func deniedRows(agentID, tool string) int {
	n := 0
	for _, e := range auditRowsFor(agentID) {
		if e.Tool == tool && e.Result == "denied" {
			n++
		}
	}
	return n
}

// Every agent tool that writes chat text refuses every protocol frame, sends
// nothing, and leaves one denied row in the audit log.
func TestAgentChatToolsRefuseProtocolFrames(t *testing.T) {
	const id = "chat-guard-tools"
	cs := chatAgent(t, id)
	sends := captureChatSends(t)

	tools := map[string]func(text string) map[string]any{
		"br_send_message": func(s string) map[string]any { return map[string]any{"uid": bystander, "message": s} },
		"br_send_message_image": func(s string) map[string]any {
			return map[string]any{"uid": bystander, "path": "pic.png", "message": s}
		},
		"br_send_groupchat_message": func(s string) map[string]any { return map[string]any{"gcid": testGC, "message": s} },
		"br_send_groupchat_image":   func(s string) map[string]any { return map[string]any{"gcid": testGC, "path": "pic.png", "message": s} },
		"br_rtdt_chat":              func(s string) map[string]any { return map[string]any{"rv": testGC, "message": s} },
		"br_send_message_file_offer": func(s string) map[string]any {
			return map[string]any{"uid": bystander, "fid": strings.Repeat("ab", 32), "message": s}
		},
		"br_send_groupchat_file_offer": func(s string) map[string]any {
			return map[string]any{"gcid": testGC, "fid": strings.Repeat("ab", 32), "message": s}
		},
	}
	for tool, args := range tools {
		for kind, frame := range protocolFrames {
			before := deniedRows(id, tool)
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args(frame)})
			if err != nil {
				t.Fatalf("%s/%s: transport error: %v", tool, kind, err)
			}
			if !res.IsError || !strings.Contains(resultText(res), "--tag[") {
				t.Errorf("%s/%s: not refused: %s", tool, kind, resultText(res))
			}
			if after := deniedRows(id, tool); after != before+1 {
				t.Errorf("%s/%s: denied audit rows %d -> %d, want one more", tool, kind, before, after)
			}
		}
	}
	if sends.total() != 0 {
		t.Fatalf("frames were sent: %+v", sends)
	}
}

// Plain text still goes out on each channel, and the image tools still send
// the tag they build themselves.
func TestAgentChatToolsSendPlainText(t *testing.T) {
	cs := chatAgent(t, "chat-guard-plain")
	sends := captureChatSends(t)
	call := func(tool string, args map[string]any) {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %s", tool, err, resultText(res))
		}
	}
	call("br_send_message", map[string]any{"uid": bystander, "message": "hello"})
	call("br_send_groupchat_message", map[string]any{"gcid": testGC, "message": "hello all"})
	call("br_rtdt_chat", map[string]any{"rv": testGC, "message": "hello call"})
	call("br_send_message_image", map[string]any{"uid": bystander, "path": "pic.png", "message": "look"})
	call("br_send_groupchat_image", map[string]any{"gcid": testGC, "path": "pic.png"})

	if len(sends.pm) != 2 || sends.pm[0] != "hello" || !strings.HasPrefix(sends.pm[1], "look\n--embed[") {
		t.Errorf("private sends: %q", sends.pm)
	}
	if len(sends.gc) != 2 || sends.gc[0] != "hello all" || !strings.HasPrefix(sends.gc[1], "--embed[") {
		t.Errorf("group sends: %q", sends.gc)
	}
	if len(sends.call) != 1 || sends.call[0] != "hello call" {
		t.Errorf("call sends: %q", sends.call)
	}
}

func withSharedFiles(t *testing.T, files ...map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"files": files})
	if err != nil {
		t.Fatal(err)
	}
	prev := sharedFilesList
	sharedFilesList = func(context.Context) (json.RawMessage, error) { return raw, nil }
	t.Cleanup(func() { sharedFilesList = prev })
}

// An offer names a file by id only: the tag is built from the share record, and
// a file the reader could not fetch is not offered.
func TestAgentFileOfferTools(t *testing.T) {
	cs := chatAgent(t, "chat-guard-offer")
	sends := captureChatSends(t)
	global, scoped, other := strings.Repeat("a1", 32), strings.Repeat("b2", 32), strings.Repeat("c3", 32)
	withSharedFiles(t,
		map[string]any{"fid": global, "filename": "guide[v2],final.pdf", "cost": 150000, "size": 4096, "global": true},
		map[string]any{"fid": scoped, "filename": "notes.txt", "cost": 0, "size": 12, "global": false, "shares": []string{strings.ToUpper(bystander)}},
		map[string]any{"fid": other, "filename": "private.zip", "cost": 0, "size": 9, "global": false, "shares": []string{overseer}},
	)
	call := func(tool string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: transport error: %v", tool, err)
		}
		return res
	}
	for name, tc := range map[string]struct {
		tool string
		args map[string]any
	}{
		"unknown id":            {"br_send_message_file_offer", map[string]any{"uid": bystander, "fid": strings.Repeat("ee", 32)}},
		"not a file id":         {"br_send_message_file_offer", map[string]any{"uid": bystander, "fid": "guide.pdf"}},
		"shared with another":   {"br_send_message_file_offer", map[string]any{"uid": bystander, "fid": other}},
		"scoped file in a room": {"br_send_groupchat_file_offer", map[string]any{"gcid": testGC, "fid": scoped}},
	} {
		if res := call(tc.tool, tc.args); !res.IsError {
			t.Errorf("%s: offered: %s", name, resultText(res))
		}
	}
	if sends.total() != 0 {
		t.Fatalf("a refused offer was sent: %+v", sends)
	}

	if res := call("br_send_message_file_offer", map[string]any{"uid": bystander, "fid": scoped, "message": "here you go"}); res.IsError {
		t.Fatalf("scoped offer: %s", resultText(res))
	}
	if res := call("br_send_groupchat_file_offer", map[string]any{"gcid": testGC, "fid": strings.ToUpper(global)}); res.IsError {
		t.Fatalf("global offer: %s", resultText(res))
	}
	wantPM := "here you go\n--embed[download=" + scoped + ",filename=notes.txt,type=text/plain,size=12]--"
	if len(sends.pm) != 1 || sends.pm[0] != wantPM {
		t.Errorf("private offer %q, want %q", sends.pm, wantPM)
	}
	wantGC := "--embed[download=" + global + ",filename=guidev2final.pdf,type=application/pdf,size=4096,cost=150000]--"
	if len(sends.gc) != 1 || sends.gc[0] != wantGC {
		t.Errorf("group offer %q, want %q", sends.gc, wantGC)
	}
}

// No tool may call a chat send function directly: the three doors in
// chat_guard.go are the only callers, so a tool added later inherits the rule.
func TestAgentChatSendsOnlyThroughTheDoors(t *testing.T) {
	direct := regexp.MustCompile(`rpc\.(BrclientdSendPM|BrclientdGCMessage|BrclientdRTDTChat)\(|\b(sendAgentPM|sendAgentGC|sendAgentCallChat)\(`)
	files, err := filepath.Glob("tools_*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no tool files found: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if direct.MatchString(line) {
				t.Errorf("%s:%d sends chat past the doors: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
