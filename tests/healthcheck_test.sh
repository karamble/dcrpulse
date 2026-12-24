#!/bin/sh
# Checks the healthcheck command of the daemon images: the five copies stay
# identical, and the verdict follows the wrapper's state file, the daemon's
# process and its port.
set -u
cd "$(dirname "$0")/.."
COPIES="dcrd/healthcheck.sh dcrwallet/healthcheck.sh dcrlnd/healthcheck.sh dcrdex/healthcheck.sh brclientd/healthcheck.sh"
TMP=$(mktemp -d)
LIVE_PID=""
LISTEN_PID=""
trap 'kill ${LIVE_PID} ${LISTEN_PID} 2>/dev/null; rm -rf "${TMP}"' EXIT
fail=0

for c in ${COPIES}; do
    cmp -s "${c}" dcrd/healthcheck.sh || { echo "FAIL: ${c} differs from dcrd/healthcheck.sh"; fail=1; }
done

# A stand-in for nc -z, so the test does not depend on the host's netcat.
mkdir "${TMP}/bin"
cat > "${TMP}/bin/nc" <<'PY'
#!/usr/bin/env python3
import socket, sys
try:
    socket.create_connection((sys.argv[-2], int(sys.argv[-1])), 3).close()
except OSError:
    sys.exit(1)
PY
chmod +x "${TMP}/bin/nc"

cat > "${TMP}/listen.py" <<'PY'
import socket, sys
s = socket.socket()
s.bind(("127.0.0.1", 0))
s.listen()
open(sys.argv[1], "w").write(str(s.getsockname()[1]))
while True:
    s.accept()[0].close()
PY
python3 "${TMP}/listen.py" "${TMP}/port" &
LISTEN_PID=$!
i=0
while [ ! -s "${TMP}/port" ] && [ "${i}" -lt 50 ]; do i=$((i + 1)); sleep 0.1; done
OPEN_PORT=$(cat "${TMP}/port")
CLOSED_PORT=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')

sleep 300 &
LIVE_PID=$!
sh -c 'exit 0' &
DEAD_PID=$!
wait "${DEAD_PID}"

STATE="${TMP}/state.json"
NOW=$(date +%s)

# check <name> <want> <probe> <port>
check() {
    PATH="${TMP}/bin:${PATH}" HEALTHCHECK_STATE="${STATE}" HEALTHCHECK_PROBE="$3" HEALTHCHECK_PORT="$4" \
        sh dcrd/healthcheck.sh
    got=$?
    [ "${got}" = "$2" ] || { echo "FAIL: $1: exit ${got}, want $2"; fail=1; }
}
state() {
    echo "{\"running\":\"w\",\"pid\":$1,\"started\":$2,\"tor\":false,\"torRev\":\"0\"}" > "${STATE}"
}

rm -f "${STATE}"
check "no state file" 1 tcp "${OPEN_PORT}"

state 0 0
check "no daemon on purpose" 0 tcp "${CLOSED_PORT}"

state "${LIVE_PID}" "${NOW}"
touch -d "@$((NOW - 120))" "${STATE}"
check "stale state file" 1 tcp "${OPEN_PORT}"

state "${DEAD_PID}" "$((NOW - 600))"
check "daemon gone" 1 tcp "${OPEN_PORT}"

state "${LIVE_PID}" "${NOW}"
check "port answers" 0 tcp "${OPEN_PORT}"
check "port closed, just started" 1 tcp "${CLOSED_PORT}"
check "no probe, just started" 1 "" ""

state "${LIVE_PID}" "$((NOW - 40))"
check "port closed, up for a while" 0 tcp "${CLOSED_PORT}"
check "no probe, up for a while" 0 "" ""

echo "{\"running\":\"w\",\"pid\":${LIVE_PID},\"tor\":false,\"torRev\":\"0\"}" > "${STATE}"
check "no start time recorded" 0 tcp "${CLOSED_PORT}"

[ "${fail}" = 0 ] && echo "healthcheck: ok"
exit "${fail}"
