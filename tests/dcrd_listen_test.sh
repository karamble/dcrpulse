#!/bin/sh
# Checks which listener the dcrd wrapper asks for: none of its own on the
# default P2P port, one on a changed port on clearnet, none through the Tor
# proxy, and the onion service's own listener whatever the port.
set -u
cd "$(dirname "$0")/.."
TMP=$(mktemp -d)
trap 'rm -rf "${TMP}"' EXIT
fail=0

mkdir -p "${TMP}/tor/dcrd-hs"
for fn in tor_field build_tor_args build_listen_args; do
    sed -n "/^${fn}() {\$/,/^}\$/p" dcrd/docker-entrypoint.sh
done | sed "s|/app-data/tor|${TMP}/tor|g" > "${TMP}/fn.sh"
grep -q '^build_listen_args() {$' "${TMP}/fn.sh" || { echo "FAIL: no build_listen_args in the dcrd wrapper"; exit 1; }
. "${TMP}/fn.sh"

TOR_POINTER="${TMP}/tor.json"
TOR_PROXY_IP=tor
TOR_PROXY_PORT=9050
ONION="abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx.onion"

# check <name> <pointer> <port> <want listen args> <want in tor args>
check() {
    printf '%s' "$2" > "${TOR_POINTER}"
    DCRD_P2P_PORT="$3"
    build_tor_args
    build_listen_args
    [ "${LISTEN_ARGS}" = "$4" ] || { echo "FAIL: $1: listen args '${LISTEN_ARGS}', want '$4'"; fail=1; }
    case " ${TOR_ARGS} " in
        *" $5 "*) ;;
        *) [ -z "$5" ] && [ -z "${TOR_ARGS}" ] || { echo "FAIL: $1: tor args '${TOR_ARGS}', want '$5' in them"; fail=1; } ;;
    esac
}

CLEARNET='{"enabled":false,"rev":1}'
PROXY='{"enabled":true,"isolation":true,"dcrdOnion":false,"rev":2}'
WITH_ONION='{"enabled":true,"isolation":true,"dcrdOnion":true,"rev":3}'
printf '%s\n' "${ONION}" > "${TMP}/tor/dcrd-hs/hostname"

check "clearnet, port unset" "${CLEARNET}" "" "" ""
check "clearnet, default port" "${CLEARNET}" 9108 "" ""
check "clearnet, changed port" "${CLEARNET}" 39108 "--listen=:39108" ""
check "clearnet, not a number" "${CLEARNET}" "9108 --nolisten" "" ""
check "proxy, changed port" "${PROXY}" 39108 "" "--proxy=tor:9050"
check "onion service, changed port" "${WITH_ONION}" 39108 "" "--listen=0.0.0.0:9108"
check "onion service, default port" "${WITH_ONION}" 9108 "" "--externalip=${ONION}:9108"

[ "${fail}" = 0 ] && echo "dcrd_listen: ok"
exit "${fail}"
