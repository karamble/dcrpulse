#!/bin/sh
# Copyright (c) 2015-2025 The Decred developers
# Use of this source code is governed by an ISC
# license that can be found in the LICENSE file.

set -e

WALLET_DIR="/app-data/dcrwallet"
CERT_DIR="/app-data/dcrd"
RPC_CERT="${CERT_DIR}/rpc.cert"
RPC_KEY="${CERT_DIR}/rpc.key"

mkdir -p "${WALLET_DIR}"
# Pre-create mountpoints inside the shared /app-data volume so downstream
# containers (dcrlnd, brclientd, dashboard) can bind their own data on top
# of the read-only outer /app-data mount. Required for both fresh installs
# and upgrades where new containers add nested mounts.
mkdir -p /app-data/dcrlnd /app-data/brclientd /app-data/dcrdex

# Nothing runs yet, so a stop during the certificate wait just exits.
trap 'exit 0' INT TERM

if [ ! -f "${RPC_CERT}" ] || [ ! -f "${RPC_KEY}" ]; then
    echo "Waiting for dcrd to generate certificates..."
    
    for i in $(seq 1 60); do
        if [ -f "${RPC_CERT}" ] && [ -f "${RPC_KEY}" ]; then
            echo "✓ RPC certificates found"
            break
        fi
        sleep 1
        if [ $i -eq 60 ]; then
            echo "ERROR: Timeout waiting for RPC certificates"
            exit 1
        fi
    done
else
    echo "✓ Using RPC certificates from dcrd"
fi

echo "Starting dcrwallet..."
echo "  RPC: 0.0.0.0:9110"
echo "  gRPC: 0.0.0.0:9111"
echo "  dcrd: ${DCRD_RPC_HOST:-dcrd}:9109"

# Tor is toggled at runtime via the shared pointer the dashboard writes: the
# proxy endpoint comes from env, the on/off decision from the pointer (absent
# pointer means disabled). dcrd stays on a direct connection (--nodcrdproxy);
# only the wallet's own outbound traffic is proxied. Parsed with sed so a false
# boolean reads correctly (jq's // would coalesce a false value to the default).
TOR_POINTER="/app-data/control/tor.json"

tor_field() {
    [ -f "${TOR_POINTER}" ] || { echo "$2"; return; }
    v=$(sed -n "s/.*\"$1\"[[:space:]]*:[[:space:]]*\"\{0,1\}\([A-Za-z0-9]*\).*/\1/p" "${TOR_POINTER}" 2>/dev/null | head -1)
    # A pointer that exists but gives no clear answer is damaged; read it as
    # Tor on, as the dashboard does, rather than dropping to clearnet.
    if [ "$1" = enabled ] && [ "${v}" != true ] && [ "${v}" != false ]; then echo true; return; fi
    [ -n "${v}" ] && echo "${v}" || echo "$2"
}

build_tor_args() {
    TOR_ARGS=""
    [ "$(tor_field enabled false)" = "true" ] || return
    [ -n "${TOR_PROXY_IP}" ] && [ -n "${TOR_PROXY_PORT}" ] || return
    TOR_ARGS="--proxy=${TOR_PROXY_IP}:${TOR_PROXY_PORT} --nodcrdproxy"
    if [ "$(tor_field isolation true)" = "true" ]; then
        TOR_ARGS="${TOR_ARGS} --torisolation --circuitlimit=$(tor_field circuitLimit 32)"
    fi
}

echo ""
echo "Wallet creation available via web interface"
echo ""

# Multi-wallet supervisor. dcrwallet serves one wallet per process, with the
# wallet directory fixed by --appdata at launch, so switching wallets means
# relaunching the daemon against a different appdata. The dashboard cannot
# control this container, so it writes the selected wallet to a pointer file in
# the shared control directory; this loop launches dcrwallet for that wallet and
# relaunches it when the selection changes. The container stays up; only the
# inner dcrwallet process cycles.
# The supervisor must survive transient errors (a malformed pointer, a guarded
# signal to a dead pid), so relax the fail-fast set in the preamble.
set +e

DEFAULT_WALLET_NAME="default-wallet"
CONTROL_DIR="${WALLET_DIR}/control"
# Shared, dashboard-written selected-wallet pointer read by every service
# supervisor. State stays per service.
SELECTED="/app-data/control/selected.json"
STATE="${CONTROL_DIR}/state.json"
mkdir -p "${CONTROL_DIR}"

CHILD_PID=""
RUNNING_NAME=""
RUNNING_APPDATA=""
RUNNING_TOR_REV="__none__"
# The sync-mode pointer (full node or SPV); a rev change restarts the wallet so
# everything connected to it notices the new mode.
CHAIN_POINTER="/app-data/control/chain.json"
RUNNING_CHAIN_REV="__none__"
chain_rev() {
    [ -f "${CHAIN_POINTER}" ] || { echo 0; return; }
    jq -r '.rev // 0' "${CHAIN_POINTER}" 2>/dev/null || echo 0
}

start_wallet() {
    appdata="$1"
    mkdir -p "${appdata}"
    build_tor_args
    # shellcheck disable=SC2086
    dcrwallet \
        --appdata="${appdata}" \
        --username="${DCRWALLET_RPC_USER}" \
        --password="${DCRWALLET_RPC_PASS}" \
        --rpclisten=0.0.0.0:9110 \
        --rpccert="${RPC_CERT}" \
        --rpckey="${RPC_KEY}" \
        --dcrdusername="${DCRD_RPC_USER}" \
        --dcrdpassword="${DCRD_RPC_PASS}" \
        --rpcconnect="${DCRD_RPC_HOST:-dcrd}:9109" \
        --cafile="${RPC_CERT}" \
        --grpclisten=0.0.0.0:9111 \
        --clientcafile="${RPC_CERT}" \
        --gaplimit="${DCRWALLET_GAP_LIMIT:-20}" \
        --noinitialload \
        --mixing \
        $TOR_ARGS &
    CHILD_PID=$!
    CHILD_STARTED=$(date +%s)
}

stop_child() {
    [ -z "${CHILD_PID}" ] && return
    # Decrediton's stop: interrupt, interrupt again after two seconds, then wait
    # as long as the daemon needs; docker's stop_grace_period is the only limit.
    kill -INT "${CHILD_PID}" 2>/dev/null
    i=0
    while [ "${i}" -lt 2 ] && kill -0 "${CHILD_PID}" 2>/dev/null; do
        i=$((i + 1))
        sleep 1 & wait $!
    done
    kill -INT "${CHILD_PID}" 2>/dev/null
    while :; do
        wait "${CHILD_PID}" 2>/dev/null
        CHILD_STATUS=$?
        kill -0 "${CHILD_PID}" 2>/dev/null || break
    done
    CHILD_PID=""
}

write_state() {
    pid="${CHILD_PID:-0}"
    started=0
    [ -n "${CHILD_PID}" ] && started="${CHILD_STARTED:-0}"
    tor_on=false
    [ -n "${CHILD_PID}" ] && [ -n "${TOR_ARGS}" ] && tor_on=true
    cat > "${STATE}.tmp" <<EOF
{"running":"${RUNNING_NAME}","appdata":"${RUNNING_APPDATA}","pid":${pid:-0},"started":${started},"epoch":${1:-0},"tor":${tor_on},"torRev":"${RUNNING_TOR_REV}","chainRev":"${RUNNING_CHAIN_REV}"}
EOF
    mv "${STATE}.tmp" "${STATE}"
}

shutdown() {
    CHILD_STATUS=0
    stop_child
    exit "${CHILD_STATUS:-0}"
}
trap shutdown INT TERM

while true; do
    # Default to the legacy single-wallet appdata so fresh installs and
    # upgraded watch-only deployments come up exactly as before until the
    # dashboard writes a selection.
    DESIRED_NAME="${DEFAULT_WALLET_NAME}"
    DESIRED_APPDATA="${WALLET_DIR}"
    EPOCH=0
    if [ -f "${SELECTED}" ]; then
        DESIRED_NAME=$(jq -r '.name // ""' "${SELECTED}" 2>/dev/null)
        sel_appdata=$(jq -r '.appdata // ""' "${SELECTED}" 2>/dev/null)
        EPOCH=$(jq -r '.epoch // 0' "${SELECTED}" 2>/dev/null)
        [ -n "${sel_appdata}" ] && DESIRED_APPDATA="${sel_appdata}"
    fi

    # Empty name means the user closed the wallet: idle with no child running.
    if [ -z "${DESIRED_NAME}" ]; then
        [ -n "${CHILD_PID}" ] && stop_child
        RUNNING_NAME=""
        RUNNING_APPDATA=""
        write_state "${EPOCH}"
        sleep 2 & wait $!
        continue
    fi

    # Reap an unexpectedly exited child so it is relaunched below.
    if [ -n "${CHILD_PID}" ] && ! kill -0 "${CHILD_PID}" 2>/dev/null; then
        wait "${CHILD_PID}" 2>/dev/null
        CHILD_PID=""
        RUNNING_APPDATA=""
    fi

    TOR_REV=$(tor_field rev 0)
    CHAIN_REV=$(chain_rev)
    if [ "${DESIRED_APPDATA}" != "${RUNNING_APPDATA}" ] || [ "${TOR_REV}" != "${RUNNING_TOR_REV}" ] || [ "${CHAIN_REV}" != "${RUNNING_CHAIN_REV}" ] || [ -z "${CHILD_PID}" ]; then
        if [ -n "${CHILD_PID}" ]; then
            echo "Restarting dcrwallet ('${RUNNING_NAME}' -> '${DESIRED_NAME}', tor rev ${TOR_REV}, chain rev ${CHAIN_REV})"
            stop_child
        fi
        echo "Starting dcrwallet for wallet '${DESIRED_NAME}' (appdata ${DESIRED_APPDATA})"
        start_wallet "${DESIRED_APPDATA}"
        RUNNING_NAME="${DESIRED_NAME}"
        RUNNING_APPDATA="${DESIRED_APPDATA}"
        RUNNING_TOR_REV="${TOR_REV}"
        RUNNING_CHAIN_REV="${CHAIN_REV}"
    fi

    write_state "${EPOCH}"
    sleep 2 & wait $!
done
