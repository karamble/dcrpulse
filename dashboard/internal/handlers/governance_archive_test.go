// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// cappedRepeatReader streams `{"format":"dcrpulse-politeia-archive","extra":"AAAA...`
// up to hardStopBytes so an uncapped handler fails fast in tests without OOMing.
type cappedRepeatReader struct {
	prefix   []byte
	read     int64
	hardStop int64
}

func (r *cappedRepeatReader) Read(p []byte) (int, error) {
	if r.read >= r.hardStop {
		return 0, errors.New("test safety stop reached: handler read past 140 MiB without enforcing a body cap")
	}
	rem := r.hardStop - r.read
	if int64(len(p)) > rem {
		p = p[:rem]
	}
	n := 0
	if len(r.prefix) > 0 {
		c := copy(p, r.prefix)
		r.prefix = r.prefix[c:]
		n += c
		p = p[c:]
	}
	for i := range p {
		p[i] = 'A'
	}
	n += len(p)
	r.read += int64(n)
	return n, nil
}

func TestImportPoliteiaArchiveHandlerRejectsOversizedStream(t *testing.T) {
	const safetyStop = 140 << 20 // 140 MiB
	body := &cappedRepeatReader{
		prefix:   []byte(`{"format":"dcrpulse-politeia-archive","proposals":[{"summary":{"status":"`),
		hardStop: safetyStop,
	}
	req := httptest.NewRequest(http.MethodPost, "/api/wallet/governance/archive/import", io.NopCloser(body))
	w := httptest.NewRecorder()
	ImportPoliteiaArchiveHandler(w, req)

	if body.read >= safetyStop {
		t.Fatalf("ImportPoliteiaArchiveHandler read %d bytes without a body limit (status=%d body=%q)",
			body.read, w.Code, w.Body.String())
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d (%s)", w.Code, http.StatusRequestEntityTooLarge, w.Body.String())
	}
}
