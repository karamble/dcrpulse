#!/bin/sh
# Copyright (c) 2015-2026 The Decred developers
# Use of this source code is governed by an ISC
# license that can be found in the LICENSE file.

# Container health for a daemon run by a wrapper. Healthy while the wrapper
# is alive and its daemon is idle on purpose, answering, or up for a while.
STATE="${HEALTHCHECK_STATE:?}"

field() {
    sed -n "s/.*\"$1\":\([0-9][0-9]*\).*/\1/p" "${STATE}" 2>/dev/null
}

probe() {
    case "${HEALTHCHECK_PROBE}" in
        tls) echo | timeout 5 openssl s_client -connect "127.0.0.1:${HEALTHCHECK_PORT}" -quiet -verify_quiet >/dev/null 2>&1 ;;
        tcp) nc -z -w 3 127.0.0.1 "${HEALTHCHECK_PORT}" >/dev/null 2>&1 ;;
        *) return 1 ;;
    esac
}

now=$(date +%s)
changed=$(stat -c %Y "${STATE}" 2>/dev/null) || exit 1
[ $((now - changed)) -lt 60 ] || exit 1

# No daemon on purpose: SPV mode, no wallet open or the service not set up.
pid=$(field pid)
[ "${pid:-0}" -gt 0 ] || exit 0
kill -0 "${pid}" 2>/dev/null || exit 1
probe && exit 0

# A daemon can keep its port closed for long, dcrd during a database upgrade,
# so staying up counts. One that keeps exiting never gets this old. A wrapper
# from before the start time was recorded passes.
started=$(field started)
[ -z "${started}" ] || [ $((now - started)) -ge 30 ]
