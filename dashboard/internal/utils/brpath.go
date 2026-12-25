// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package utils

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// SafeBRPath reports whether p is a safe relative name to hand to brclientd.
// Rejects an empty or over-long name, NUL and backslash, an absolute path, and
// any empty, ".", or ".." segment. Shared by the dashboard routes and the agent
// tools so the two surfaces cannot drift apart.
func SafeBRPath(p string) bool {
	if p == "" || len(p) > 255 {
		return false
	}
	if strings.ContainsRune(p, 0) || strings.ContainsRune(p, '\\') || strings.HasPrefix(p, "/") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// SafeStoreMediaPath is SafeBRPath plus a denylist for the store's file
// endpoints: .tmpl/.tmp must never be created or served as "media" because the
// store parses and executes *.tmpl as Go templates. The template routes
// deliberately use SafeBRPath instead, since a template legitimately ends in
// .tmpl.
func SafeStoreMediaPath(p string) bool {
	if !SafeBRPath(p) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		lower := strings.ToLower(strings.TrimRight(seg, ". "))
		if lower == "" || strings.HasSuffix(lower, ".tmpl") || strings.HasSuffix(lower, ".tmp") {
			return false
		}
	}
	return true
}

// SafeStoreSKU reports whether sku is safe for storefront product routes,
// cover filenames (covers/<sku>.jpg), and generated Go templates. It restricts
// SKUs to 1-128 ASCII letters, digits, '.', '_', and '-', forbidding leading
// dots, "..", and template extensions.
func SafeStoreSKU(sku string) bool {
	if sku == "" || len(sku) > 128 || sku[0] == '.' || strings.Contains(sku, "..") {
		return false
	}
	for i := 0; i < len(sku); i++ {
		c := sku[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
		if !ok {
			return false
		}
	}
	lower := strings.ToLower(strings.TrimRight(sku, "."))
	if lower == "" || strings.HasSuffix(lower, ".tmpl") || strings.HasSuffix(lower, ".tmp") {
		return false
	}
	return true
}

// SanitizeBRFormData coerces submitted Bison Relay page form values to the JSON
// types declared in fieldTypes: intinput -> integer number, anything else ->
// string. Data that is not a JSON object or that has no field types is returned
// unchanged.
func SanitizeBRFormData(data json.RawMessage, fieldTypes map[string]string) json.RawMessage {
	if len(data) == 0 || len(fieldTypes) == 0 {
		return data
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return data
	}
	for k, v := range obj {
		if fieldTypes[k] == "intinput" {
			obj[k] = brFormInt(v)
		} else {
			obj[k] = brFormString(v)
		}
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return data
	}
	return b
}

func brFormInt(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	default:
		return 0
	}
}

func brFormString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", t)
	}
}
