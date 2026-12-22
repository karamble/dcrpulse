// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateDecredPulseBotURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://bot.example":              "https://bot.example",
		" https://bot.example// ":          "https://bot.example",
		"https://bot.example:8443/brulse/": "https://bot.example:8443/brulse",
		"http://abcdefghijklmnop.onion":    "http://abcdefghijklmnop.onion",
		"https://203.0.113.7":              "",
		"https://8.8.8.8:8443":             "https://8.8.8.8:8443",
	} {
		u, err := ValidateDecredPulseBotURL(in)
		switch {
		case want == "" && err == nil:
			t.Errorf("%q accepted as %s", in, u)
		case want != "" && (err != nil || u.String() != want):
			t.Errorf("%q: %v %v, want %s", in, u, err, want)
		}
	}
	for _, in := range []string{
		"",
		"bot.example",
		"ftp://bot.example",
		"http://bot.example",
		"https://user:pw@bot.example",
		"https://bot.example?x=1",
		"https://bot.example/#frag",
		"https://bot.example/a b",
		"https://localhost",
		"https://dev.localhost:8080",
		"https://127.0.0.1",
		"https://10.0.0.5:8080",
		"https://192.168.1.10",
		"https://100.64.0.1",
		"https://169.254.169.254",
		"https://[::1]",
		"https://bot.example:0",
		"https://bot.example:70000",
		"https://",
	} {
		if u, err := ValidateDecredPulseBotURL(in); err == nil {
			t.Errorf("%q accepted as %s", in, u)
		}
	}
}

func TestBotErrorText(t *testing.T) {
	got := botErrorText(strings.NewReader("  cooldown active\n for this identity;\tretry in 23h\x00\x1b[31m  "))
	if got != "cooldown active for this identity; retry in 23h [31m" {
		t.Fatalf("cleaned text %q", got)
	}
	if n := len([]rune(botErrorText(strings.NewReader(strings.Repeat("é", 5000))))); n != 200 {
		t.Fatalf("long text kept %d characters, want 200", n)
	}
}

// Only the address the environment names skips the settings rule; any other
// one is checked and gets the pinned client.
func TestNewBotTarget(t *testing.T) {
	t.Setenv("BRULSE_API_URL", "http://127.0.0.1:8080/")
	target, err := newBotTarget("http://127.0.0.1:8080")
	if err != nil || target.client != externalHTTPClient || target.base.String() != "http://127.0.0.1:8080" {
		t.Fatalf("environment address: %+v %v", target, err)
	}
	if _, err := newBotTarget("http://10.0.0.5:8080"); err == nil {
		t.Fatal("a private address that the environment does not name was accepted")
	}
	target, err = newBotTarget("https://bot.example/")
	if err != nil || target.client != publicHTTPClient || target.base.String() != "https://bot.example" {
		t.Fatalf("settings address: %+v %v", target, err)
	}
	t.Setenv("BRULSE_API_URL", "")
	if _, err := newBotTarget("http://127.0.0.1:8080"); err == nil {
		t.Fatal("a local address was accepted without the environment naming it")
	}
}

func TestCheckDecredPulseBotHealthAppliesTheRule(t *testing.T) {
	for _, in := range []string{"http://10.0.0.5:8080", "https://localhost", "http://bot.example"} {
		if err := CheckDecredPulseBotHealth(context.Background(), in); err == nil || strings.Contains(err.Error(), "could not reach") {
			t.Errorf("%q: %v, want a refusal before any request", in, err)
		}
	}
}

// The pinned client reaches no local listener, whatever name points at it, and
// follows no redirect.
func TestPublicHTTPClientRefusesLocalHosts(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	for _, base := range []string{srv.URL, "http://localhost" + port, "http://dev.localhost" + port} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := publicHTTPClient.Do(req)
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s was reached", base)
		}
	}
	if hits != 0 {
		t.Fatalf("the local listener saw %d request(s)", hits)
	}
	if err := publicHTTPClient.CheckRedirect(nil, nil); err == nil {
		t.Fatal("a redirect would be followed")
	}
}
