// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC license.
package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testBotUID = "1111111111111111111111111111111111111111111111111111111111111111"
const testGCID = "2222222222222222222222222222222222222222222222222222222222222222"
const testLocalUID = "0000000000000000000000000000000000000000000000000000000000000000"

func joinFixture(t *testing.T) (*communityJoinManager, *[]uint64) {
	t.Helper()
	accepted := []uint64{}
	m := &communityJoinManager{
		path: filepath.Join(t.TempDir(), "join.json"), url: func() string { return "https://custom.example" },
		identity: func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{"identity":"` + base64.StdEncoding.EncodeToString(make([]byte, 32)) + `"}`), nil
		},
		invite: func(context.Context, string, string) (DecredPulseInvite, error) {
			return DecredPulseInvite{InviteKey: "key", BotUID: testBotUID, GCID: testGCID}, nil
		},
		redeem:  func(context.Context, string) error { return nil },
		groups:  func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"gcs":[]}`), nil },
		invites: func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"invites":[]}`), nil },
		accept:  func(_ context.Context, id uint64) error { accepted = append(accepted, id); return nil },
	}
	return m, &accepted
}
func TestCommunityJoinBindsBothIdentities(t *testing.T) {
	m, accepted := joinFixture(t)
	ctx := t.Context()
	j, err := m.begin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	m.invites = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(fmt.Sprintf(`{"invites":[
 {"id":1,"name":"Decred Pulse","from":"%s","gcid":"%s","expires":%d},
 {"id":2,"name":"Decred Pulse","from":"%s","gcid":"%s","expires":%d},
 {"id":3,"name":"Renamed community","from":"%s","gcid":"%s","expires":%d}]}`,
			testLocalUID, testGCID, time.Now().Unix()+60, testBotUID, testLocalUID, time.Now().Unix()+60, testBotUID, testGCID, time.Now().Unix()+60)), nil
	}
	if err := m.acceptMatching(ctx, "forged join ID"); err == nil {
		t.Fatal("accepted forged join")
	}
	if err := m.acceptMatching(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	if len(*accepted) != 1 || (*accepted)[0] != 3 {
		t.Fatalf("accepted %v", *accepted)
	}
	// Name never establishes success; actual local membership is required.
	for _, tc := range []struct {
		id     string
		member bool
		uid    string
		want   bool
	}{
		{testLocalUID, true, testLocalUID, false}, {testGCID, false, testLocalUID, false}, {testGCID, true, testBotUID, false}, {testGCID, true, testLocalUID, true},
	} {
		m.groups = func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(fmt.Sprintf(`{"gcs":[{"id":%q,"name":"Decred Pulse","local_is_member":%t,"members":[%q]}]}`, tc.id, tc.member, tc.uid)), nil
		}
		got, err := m.status(ctx)
		if err != nil || got.Joined != tc.want {
			t.Fatalf("status %+v %v", got, err)
		}
	}
}
func TestCommunityJoinResumeAndChanges(t *testing.T) {
	m, accepted := joinFixture(t)
	ctx := t.Context()
	calls := 0
	original := m.invite
	m.invite = func(c context.Context, b, u string) (DecredPulseInvite, error) { calls++; return original(c, b, u) }
	j, err := m.begin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	// Independent coordinator instance reads only durable state after restart.
	restored, _ := joinFixture(t)
	restored.path = m.path
	restored.invite = m.invite
	resumed, err := restored.begin(ctx, false)
	if err != nil || resumed.ID != j.ID || calls != 1 {
		t.Fatalf("resume %+v %v calls %d", resumed, err, calls)
	}
	m.url = func() string { return "https://different.example" }
	if err := m.acceptMatching(ctx, j.ID); err == nil {
		t.Fatal("changed URL accepted old binding")
	}
	if got, err := m.status(ctx); err != nil || got != nil {
		t.Fatal("stale target reported")
	}
	m.url = restored.url
	m.identity = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{"identity":"` + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))) + `"}`), nil
	}
	if err := m.acceptMatching(ctx, j.ID); err == nil {
		t.Fatal("changed identity accepted old binding")
	}
	if len(*accepted) != 0 {
		t.Fatal("unexpected acceptance")
	}
}
func TestCommunityJoinDelayedExpiredAndUncertain(t *testing.T) {
	m, accepted := joinFixture(t)
	ctx := t.Context()
	m.redeem = func(context.Context, string) error { return errors.New("timeout after possible delivery") }
	if _, err := m.begin(ctx, false); err == nil {
		t.Fatal("redemption failure hidden")
	}
	j, err := m.status(ctx)
	if err != nil || j.Status != "uncertain" {
		t.Fatalf("lost uncertain attempt %+v %v", j, err)
	}
	if err := m.acceptMatching(ctx, j.ID); err != nil {
		t.Fatal(err)
	} // no invite yet
	for _, item := range []struct {
		accepted bool
		expires  int64
	}{{false, 1}, {true, time.Now().Unix() + 100}} {
		m.invites = func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(fmt.Sprintf(`{"invites":[{"id":4,"from":%q,"gcid":%q,"accepted":%t,"expires":%d}]}`, testBotUID, testGCID, item.accepted, item.expires)), nil
		}
		if err := m.acceptMatching(ctx, j.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(*accepted) != 0 {
		t.Fatal("accepted expired/already accepted invite")
	}
	m.invites = func(context.Context) (json.RawMessage, error) {
		m.url = func() string { return "changed" }
		return json.RawMessage(fmt.Sprintf(`{"invites":[{"id":5,"from":%q,"gcid":%q,"expires":%d}]}`, testBotUID, testGCID, time.Now().Unix()+100)), nil
	}
	if err := m.acceptMatching(ctx, j.ID); err == nil {
		t.Fatal("configuration change during lookup ignored")
	}
}
func TestCommunityJoinLegacyAndPersistenceFailure(t *testing.T) {
	m, accepted := joinFixture(t)
	ctx := t.Context()
	m.invite = func(context.Context, string, string) (DecredPulseInvite, error) {
		return DecredPulseInvite{InviteKey: "legacy"}, nil
	}
	j, err := m.begin(ctx, false)
	if err != nil || j.Status != "manual" {
		t.Fatalf("legacy %+v %v", j, err)
	}
	if err := m.acceptMatching(ctx, j.ID); err == nil || len(*accepted) != 0 {
		t.Fatal("legacy autoaccepted")
	}
	m, _ = joinFixture(t)
	m.path = filepath.Join(m.path, "missing", "join.json")
	// Force a read/write failure using a parent that is an ordinary file.
	if err := os.WriteFile(filepath.Dir(filepath.Dir(m.path)), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	redeems := 0
	m.redeem = func(context.Context, string) error { redeems++; return nil }
	if _, err := m.begin(ctx, false); err == nil || redeems != 0 {
		t.Fatal("redeemed despite inaccessible state")
	}
}

// A saved join that no longer parses or validates must not block joining: it
// reads as no join, a new join replaces it, and nothing is accepted for it.
func TestCommunityJoinBrokenSaveStartsFresh(t *testing.T) {
	broken := map[string]string{
		"not json": "{",
		"invalid":  `{"join":{"id":"abc","status":"waiting"},"url":"https://custom.example","localUID":"` + testLocalUID + `"}`,
	}
	for name, content := range broken {
		m, accepted := joinFixture(t)
		ctx := t.Context()
		if err := os.WriteFile(m.path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if j, err := m.status(ctx); j != nil || err != nil {
			t.Fatalf("%s: status = %+v, %v; want no join", name, j, err)
		}
		if err := m.acceptMatching(ctx, "abc"); err == nil || len(*accepted) != 0 {
			t.Fatalf("%s: accepted an invite for a broken saved join", name)
		}
		j, err := m.begin(ctx, false)
		if err != nil || j.Status != "waiting" {
			t.Fatalf("%s: begin = %+v, %v", name, j, err)
		}
		if saved, err := m.load(); err != nil || saved == nil || saved.ID != j.ID {
			t.Fatalf("%s: saved join after begin = %+v, %v; want the new join", name, saved, err)
		}
	}

	// A file that cannot be read at all is not treated as absent: no new
	// invite is requested from the bot.
	m, _ := joinFixture(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(m.path), "file"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	m.path = filepath.Join(filepath.Dir(m.path), "file", "join.json")
	invites := 0
	m.invite = func(context.Context, string, string) (DecredPulseInvite, error) {
		invites++
		return DecredPulseInvite{}, nil
	}
	if _, err := m.begin(t.Context(), true); err == nil || invites != 0 {
		t.Fatalf("unreadable save: begin err = %v, invites = %d; want an error and no invite", err, invites)
	}
}

type communityRoundTrip func(*http.Request) (*http.Response, error)

func (f communityRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCommunityBotResponseContract(t *testing.T) {
	base, err := url.Parse("https://custom.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"inviteKey":"key","botUID":"` + testBotUID + `","gcid":"` + testGCID + `"}`, true},
		{`{"inviteKey":"legacy"}`, true}, {`{"inviteKey":"key","botUID":"` + testBotUID + `"}`, false}, {`{"inviteKey":"key","botUID":"nick","gcid":"` + testGCID + `"}`, false},
	} {
		client := &http.Client{Transport: communityRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "custom.example" || r.URL.Path != "/invite" {
				t.Fatal("configured URL not used")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
		})}
		_, err := requestBotInvite(t.Context(), botTarget{base: base, client: client}, testLocalUID, "", "")
		if (err == nil) != tc.valid {
			t.Fatalf("response %s: %v", tc.body, err)
		}
	}
}

func TestCommunityBotURLSnapshot(t *testing.T) {
	old := externalHTTPClient
	defer func() { externalHTTPClient = old }()
	t.Setenv("BRULSE_API_URL", "https://custom.example/")
	if decredPulseBotURL() != "https://custom.example" {
		t.Fatal("environment override not selected")
	}
	var paths []string
	externalHTTPClient = &http.Client{Transport: communityRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "custom.example" {
			t.Fatal("request changed bots during join")
		}
		paths = append(paths, r.URL.Path)
		body := `{"powRequired":false}`
		if r.URL.Path == "/challenge" {
			t.Setenv("BRULSE_API_URL", "https://other.example")
		} else {
			body = `{"inviteKey":"key","botUID":"` + testBotUID + `","gcid":"` + testGCID + `"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	got, err := RequestDecredPulseInvite(t.Context(), testLocalUID)
	if err != nil || got.GCID != testGCID || len(paths) != 2 || paths[0] != "/challenge" || paths[1] != "/invite" {
		t.Fatalf("snapshot %+v %v paths %v", got, err, paths)
	}
}
func TestCommunityMalformedReplacementPreservesBinding(t *testing.T) {
	m, _ := joinFixture(t)
	j, err := m.begin(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	m.invite = func(context.Context, string, string) (DecredPulseInvite, error) {
		return DecredPulseInvite{InviteKey: "key", BotUID: "nickname", GCID: testGCID}, nil
	}
	if _, err := m.begin(t.Context(), true); err == nil {
		t.Fatal("malformed replacement accepted")
	}
	got, err := m.status(t.Context())
	if err != nil || got.ID != j.ID {
		t.Fatal("valid binding lost")
	}
}

// Over a plaintext bot URL anyone on the path can hand us their own bot and
// group, so the join still asks for the key exchange but never accepts a group
// invitation on its own.
func TestCommunityJoinOverAnUnauthenticatedURLIsManual(t *testing.T) {
	pending := func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(fmt.Sprintf(`{"invites":[{"id":7,"from":"%s","gcid":"%s","expires":%d}]}`,
			testBotUID, testGCID, time.Now().Unix()+60)), nil
	}
	for _, tc := range []struct {
		url    string
		manual bool
	}{
		{"http://bot.example", true},
		{"http://203.0.113.9:8080", true},
		{"https://bot.example", false},
		{"http://abcdefghij234567.onion", false},
		{"http://127.0.0.1:8080", false},
		{"http://localhost:8080", false},
		{"http://[::1]:8080", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			m, accepted := joinFixture(t)
			m.url = func() string { return tc.url }
			m.invites = pending
			j, err := m.begin(t.Context(), false)
			if err != nil {
				t.Fatal(err)
			}
			if got := j.Status == "manual"; got != tc.manual || j.Insecure != tc.manual {
				t.Fatalf("status %q insecure %v; want manual=%v", j.Status, j.Insecure, tc.manual)
			}
			_ = m.acceptMatching(t.Context(), j.ID)
			if tc.manual && len(*accepted) != 0 {
				t.Fatalf("accepted %v over an unauthenticated URL", *accepted)
			}
			if !tc.manual && (len(*accepted) != 1 || (*accepted)[0] != 7) {
				t.Fatalf("accepted %v; want the matching invite", *accepted)
			}
		})
	}
}

func TestCommunityJoinOverAnUnauthenticatedURLStaysManualWhenRedeemFails(t *testing.T) {
	m, _ := joinFixture(t)
	m.url = func() string { return "http://bot.example" }
	m.redeem = func(context.Context, string) error { return errors.New("relay down") }
	if _, err := m.begin(t.Context(), false); err == nil {
		t.Fatal("a failed redemption was reported as success")
	}
	j, err := m.load()
	if err != nil || j == nil || j.Status != "manual" || !j.Insecure {
		t.Fatalf("saved join %+v, %v; want manual and insecure", j, err)
	}
}

// Another wallet's join with the same bot says which group to look in, so a
// member is recognised without asking the bot; its pending join stays its own.
func TestCommunityJoinRecognisesMembersOfAnotherWalletsJoin(t *testing.T) {
	m, accepted := joinFixture(t)
	ctx := t.Context()
	j, err := m.begin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(m.path)
	if err != nil {
		t.Fatal(err)
	}
	other := "7878787878787878787878787878787878787878787878787878787878787878"
	m.identity = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{"identity":"` + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))) + `"}`), nil
	}
	member := func(uid string) {
		m.groups = func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(fmt.Sprintf(`{"gcs":[{"id":%q,"local_is_member":true,"members":[%q]}]}`, testGCID, uid)), nil
		}
	}
	invites := 0
	m.invite = func(context.Context, string, string) (DecredPulseInvite, error) {
		invites++
		return DecredPulseInvite{InviteKey: "key", BotUID: testBotUID, GCID: testGCID}, nil
	}
	m.redeem = func(context.Context, string) error { t.Fatal("redeemed an invite for a member"); return nil }

	member(other)
	got, err := m.status(ctx)
	if err != nil || got == nil || !got.Joined || got.ID != "" {
		t.Fatalf("member of the saved group: %+v %v", got, err)
	}
	if err := m.acceptMatching(ctx, j.ID); err == nil || len(*accepted) != 0 {
		t.Fatal("accepted another wallet's join")
	}
	for _, restart := range []bool{false, true} {
		if got, err := m.begin(ctx, restart); err != nil || got == nil || !got.Joined || invites != 0 {
			t.Fatalf("join as a member (restart %v): %+v %v, %d invites", restart, got, err, invites)
		}
	}
	if now, _ := os.ReadFile(m.path); string(now) != string(saved) {
		t.Fatal("a member's join rewrote the saved join")
	}

	m.url = func() string { return "https://different.example" }
	if got, err := m.status(ctx); err != nil || got != nil {
		t.Fatalf("join for another bot URL: %+v %v", got, err)
	}
	m.url = func() string { return "https://custom.example" }

	member(testLocalUID)
	if got, err := m.status(ctx); err != nil || got != nil {
		t.Fatalf("not a member: %+v %v", got, err)
	}
	m.redeem = func(context.Context, string) error { return nil }
	if _, err := m.begin(ctx, false); err != nil || invites != 1 {
		t.Fatalf("a non-member's join sent %d invite requests: %v", invites, err)
	}
}

// A join over an unauthenticated URL could carry any group, so it never stands
// in for another wallet's membership.
func TestCommunityJoinIgnoresAnInsecureJoinForOtherWallets(t *testing.T) {
	m, _ := joinFixture(t)
	m.url = func() string { return "http://bot.example" }
	ctx := t.Context()
	if _, err := m.begin(ctx, false); err != nil {
		t.Fatal(err)
	}
	other := "7878787878787878787878787878787878787878787878787878787878787878"
	m.identity = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{"identity":"` + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32))) + `"}`), nil
	}
	m.groups = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(fmt.Sprintf(`{"gcs":[{"id":%q,"local_is_member":true,"members":[%q]}]}`, testGCID, other)), nil
	}
	if got, err := m.status(ctx); err != nil || got != nil {
		t.Fatalf("insecure join stood in for membership: %+v %v", got, err)
	}
}
