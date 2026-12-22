// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package archive

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

// FileFormat names an exported archive.
const FileFormat = "dcrpulse-politeia-archive"

const (
	// MaxImportBytes bounds the total size of an imported Politeia archive stream
	// across HTTP and service callers so a single stream cannot exhaust memory.
	MaxImportBytes = 128 << 20
	// MaxImportProposals bounds the number of proposal entries an archive may
	// carry so tiny invalid entries cannot amplify memory inside ImportResult.
	MaxImportProposals = 50_000
	// maxRecordedRefusals caps how many individual refusal reasons ImportResult
	// retains in memory on a malformed or wrong-key import.
	maxRecordedRefusals = 1_000
)

// ErrArchiveTooLarge reports an archive stream exceeding MaxImportBytes.
var ErrArchiveTooLarge = errors.New("Politeia archive exceeds maximum size")

// File is an exported archive. Its proposals are verified again on import;
// nothing in the file is trusted.
type File struct {
	Format        string      `json:"format"`
	SchemaVersion int         `json:"schemaVersion"`
	ServerKey     string      `json:"serverKey"`
	Proposals     []*Proposal `json:"proposals"`
}

// Export returns every archived proposal, ordered by token.
func (s *Store) Export() File {
	f := File{Format: FileFormat, SchemaVersion: SchemaVersion, ServerKey: s.serverKey}
	for _, e := range s.All() {
		f.Proposals = append(f.Proposals, e.Proposal)
	}
	sort.Slice(f.Proposals, func(i, j int) bool { return f.Proposals[i].Token() < f.Proposals[j].Token() })
	return f
}

// ImportResult is what an import stored, kept and refused.
type ImportResult struct {
	Imported int       `json:"imported"`
	Kept     int       `json:"kept"`
	Refused  []Refusal `json:"refused,omitempty"`
}

// Refusal is a proposal an import left out, and why.
type Refusal struct {
	Token  string `json:"token"`
	Reason string `json:"reason"`
}

// Import reads an exported archive one proposal at a time. Each is verified
// and stored unless the archive already holds it from Politeia or from a
// newer import; one that fails is refused and the rest go on.
func (s *Store) Import(r io.Reader) (ImportResult, error) {
	var res ImportResult
	lr := &io.LimitedReader{R: r, N: MaxImportBytes + 1}
	wrapErr := func(err error) error {
		if lr.N <= 0 {
			return ErrArchiveTooLarge
		}
		return err
	}
	dec := json.NewDecoder(lr)
	if err := expectDelim(dec, '{'); err != nil {
		return res, wrapErr(err)
	}
	format := ""
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return res, wrapErr(err)
		}
		switch t {
		case "format":
			if err := dec.Decode(&format); err != nil {
				return res, wrapErr(err)
			}
			if format != FileFormat {
				return res, errors.New("not a dcrpulse Politeia archive")
			}
		case "schemaVersion":
			var sv int
			if err := dec.Decode(&sv); err != nil {
				return res, wrapErr(err)
			}
		case "serverKey":
			var sk string
			if err := dec.Decode(&sk); err != nil {
				return res, wrapErr(err)
			}
		case "proposals":
			if format == "" {
				return res, errors.New("not a dcrpulse Politeia archive")
			}
			if err := expectDelim(dec, '['); err != nil {
				return res, wrapErr(err)
			}
			seenProposals := 0
			for dec.More() {
				seenProposals++
				if seenProposals > MaxImportProposals {
					return res, fmt.Errorf("Politeia archive exceeds %d proposals", MaxImportProposals)
				}
				var p Proposal
				if err := dec.Decode(&p); err != nil {
					return res, wrapErr(err)
				}
				if lr.N <= 0 {
					return res, ErrArchiveTooLarge
				}
				// The file's vote check and date are claims, not signatures.
				p.Source = SourceImport
				p.VoteCheck = nil
				if now := time.Now().Unix(); p.ArchivedAt > now {
					p.ArchivedAt = now
				}
				switch _, stored, err := s.put(&p, true); {
				case err != nil:
					if len(res.Refused) < maxRecordedRefusals {
						res.Refused = append(res.Refused, Refusal{Token: p.Token(), Reason: err.Error()})
					}
				case stored:
					res.Imported++
				default:
					res.Kept++
				}
			}
			if err := expectDelim(dec, ']'); err != nil {
				return res, wrapErr(err)
			}
		default:
			// A field this version does not know is skipped, so a later
			// version can add one. The size cap still bounds it.
			if err := skipValue(dec); err != nil {
				return res, wrapErr(err)
			}
			if lr.N <= 0 {
				return res, ErrArchiveTooLarge
			}
		}
	}
	if err := expectDelim(dec, '}'); err != nil {
		return res, wrapErr(err)
	}
	if lr.N <= 0 {
		return res, ErrArchiveTooLarge
	}
	if format == "" {
		return res, errors.New("not a dcrpulse Politeia archive")
	}
	return res, nil
}

// skipValue reads past one JSON value without holding it whole.
func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth <= 0 {
			return nil
		}
	}
}

func expectDelim(dec *json.Decoder, want json.Delim) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t != want {
		return fmt.Errorf("unexpected %v, want %v", t, want)
	}
	return nil
}
