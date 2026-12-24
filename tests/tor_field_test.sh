#!/bin/sh
# Checks tor_field, which every daemon wrapper uses to read the dashboard's Tor
# setting: the five copies stay identical, and a damaged setting reads as on.
set -u
cd "$(dirname "$0")/.."
WRAPPERS="dcrd/docker-entrypoint.sh dcrwallet/docker-entrypoint.sh dcrlnd/docker-entrypoint.sh dcrdex/supervisor.sh brclientd/supervisor.sh"
TMP=$(mktemp -d)
trap 'chmod -R u+rw "${TMP}"; rm -rf "${TMP}"' EXIT
fail=0

first=""
for w in ${WRAPPERS}; do
    sed -n '/^tor_field() {$/,/^}$/p' "${w}" > "${TMP}/fn"
    [ -s "${TMP}/fn" ] || { echo "FAIL: no tor_field in ${w}"; fail=1; continue; }
    if [ -z "${first}" ]; then
        first="${w}"
        cp "${TMP}/fn" "${TMP}/tor_field.sh"
    elif ! cmp -s "${TMP}/fn" "${TMP}/tor_field.sh"; then
        echo "FAIL: tor_field in ${w} differs from ${first}"; fail=1
    fi
done
. "${TMP}/tor_field.sh"

check() {
    got=$(tor_field "$2" "$3")
    [ "${got}" = "$4" ] || { echo "FAIL: $1: tor_field $2 $3 = '${got}', want '$4'"; fail=1; }
}
pointer() {
    TOR_POINTER="${TMP}/tor.json"
    rm -f "${TOR_POINTER}"
    [ "$1" = absent ] || printf '%s' "$1" > "${TOR_POINTER}"
}

pointer absent;                             check "absent" enabled false false
pointer '{"enabled":true,"rev":7}';         check "complete" enabled false true; check "complete" rev 0 7
pointer '{"enabled":false,"rev":8}';        check "off" enabled false false
pointer '';                                 check "empty" enabled false true
pointer '{"enabled":tr';                    check "torn" enabled false true
pointer '{"enabled":"yes"}';                check "unclear word" enabled false true
if [ "$(id -u)" != 0 ]; then
    pointer '{"enabled":false}'; chmod 000 "${TOR_POINTER}"
    check "unreadable" enabled false true
    chmod 600 "${TOR_POINTER}"
fi

# Verify build_tor_args rejects malformed/flag-injecting hidden-service hostnames
# in dcrd and dcrlnd wrappers while accepting valid base32 .onion addresses.
mkdir -p "${TMP}/tor/dcrd-hs" "${TMP}/tor/dcrlnd-hs"
sed -n '/^build_tor_args() {$/,/^}$/p' dcrd/docker-entrypoint.sh |
    sed "s|/app-data/tor|${TMP}/tor|g" > "${TMP}/dcrd_tor.sh"
sed -n '/^build_tor_args() {$/,/^}$/p' dcrlnd/docker-entrypoint.sh |
    sed "s|/app-data/tor|${TMP}/tor|g" > "${TMP}/dcrlnd_tor.sh"

TOR_PROXY_IP=tor
TOR_PROXY_PORT=9050
pointer '{"enabled":true,"isolation":true,"dcrdOnion":true,"lnOnion":true,"rev":1}'

VALID_ONION="abcdefghijklmnopqrstuvwxyz234567abcdefghijklmnopqrstuvwx.onion"
printf '%s\n' "${VALID_ONION}" > "${TMP}/tor/dcrd-hs/hostname"
printf '%s\n' "${VALID_ONION}" > "${TMP}/tor/dcrlnd-hs/hostname"

(
    . "${TMP}/dcrd_tor.sh"
    build_tor_args
    case "${TOR_ARGS}" in
        *"--externalip=${VALID_ONION}:9108"*) ;;
        *) echo "FAIL: dcrd build_tor_args rejected valid onion: ${TOR_ARGS}"; exit 1 ;;
    esac
) || fail=1

(
    . "${TMP}/dcrlnd_tor.sh"
    build_tor_args
    case "${LISTEN_ARGS}" in
        *"--externalip=${VALID_ONION}:9735"*) ;;
        *) echo "FAIL: dcrlnd build_tor_args rejected valid onion: ${LISTEN_ARGS}"; exit 1 ;;
    esac
) || fail=1

for bad in "foo.onion --notls" "$(printf 'foo.onion\n--notls')" ".onion" "clearnet.example.com"; do
    printf '%s\n' "${bad}" > "${TMP}/tor/dcrd-hs/hostname"
    printf '%s\n' "${bad}" > "${TMP}/tor/dcrlnd-hs/hostname"
    (
        . "${TMP}/dcrd_tor.sh"
        build_tor_args
        case "${TOR_ARGS}" in
            *--externalip=*|*--notls*) echo "FAIL: dcrd build_tor_args accepted malformed hostname '${bad}': ${TOR_ARGS}"; exit 1 ;;
        esac
    ) || fail=1
    (
        . "${TMP}/dcrlnd_tor.sh"
        build_tor_args
        case "${LISTEN_ARGS}" in
            *--externalip=*|*--notls*) echo "FAIL: dcrlnd build_tor_args accepted malformed hostname '${bad}': ${LISTEN_ARGS}"; exit 1 ;;
        esac
    ) || fail=1
done

# Verify ZimaOS and Umbrel compose files isolate /app-data subdirectories on
# dashboard rather than mounting the parent root read-write.
python3 - <<'PY' || fail=1
import sys

WANT_RW = {"/app-data/control", "/app-data/dcrwallet", "/app-data/dcrlnd", "/dashboard-data"}
WANT_RO = {"/app-data/dcrd", "/app-data/brclientd", "/app-data/dcrdex", "/app-data/tor"}

def parse_dashboard_volumes(path):
    lines = open(path, encoding="utf-8").read().splitlines()
    in_dash = False
    in_vols = False
    items = []
    cur = None
    for raw in lines:
        s = raw.strip()
        if not s or s.startswith("#"):
            continue
        indent = len(raw) - len(raw.lstrip(" "))
        if indent == 2 and s.endswith(":"):
            in_dash = (s == "dashboard:")
            in_vols = False
            continue
        if not in_dash:
            continue
        if indent == 4 and s.endswith(":"):
            in_vols = (s == "volumes:")
            continue
        if not in_vols:
            continue
        if indent == 6 and s.startswith("- "):
            val = s[2:].strip()
            if ":" in val and not val.startswith("type:"):
                parts = val.split(":")
                ro = (len(parts) >= 3 and parts[2] == "ro")
                items.append({"source": parts[0], "target": parts[1], "ro": ro})
                cur = None
            else:
                cur = {"ro": False}
                if ":" in val:
                    k, v = val.split(":", 1)
                    cur[k.strip()] = v.strip()
                items.append(cur)
        elif indent == 8 and cur is not None and ":" in s:
            k, v = s.split(":", 1)
            k, v = k.strip(), v.strip()
            if k == "read_only":
                cur["ro"] = (v == "true")
            else:
                cur[k] = v
    return items

for path, extra_ro in [
    ("dcrpulse-zimaos/docker-compose.yml", {"/secrets"}),
    ("dcrpulse-umbrel/docker-compose.yml", set()),
]:
    vols = parse_dashboard_volumes(path)
    by_target = {v.get("target"): v for v in vols}
    if "/app-data" in by_target:
        print(f"FAIL: {path} mounts parent /app-data directly on dashboard")
        sys.exit(1)
    for t in sorted(WANT_RW):
        if t not in by_target or by_target[t]["ro"]:
            print(f"FAIL: {path} missing writable mount {t}")
            sys.exit(1)
    for t in sorted(WANT_RO | extra_ro):
        if t not in by_target or not by_target[t]["ro"]:
            print(f"FAIL: {path} missing read-only mount {t}")
            sys.exit(1)
    for v in vols:
        if "secrets" in v.get("source", "") and v.get("target", "").startswith("/app-data"):
            print(f"FAIL: {path} exposes secrets under /app-data")
            sys.exit(1)
PY

[ "${fail}" = 0 ] && echo "tor_field: ok"
exit "${fail}"
