#!/bin/sh
# Verifies Makefile backup and restore targets archive and restore all six
# dcrpulse_* named volumes (app-data, dcrlnd-data, brclientd-data, dcrdex-data,
# tor-data, dashboard-data) while keeping restore compatible with legacy
# single-volume app-data archives.
set -eu

REPO_ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d)
trap 'rm -rf "${TMP}"' EXIT

export TMP
export VOL_ROOT="${TMP}/vols"
mkdir -p "${TMP}/bin" "${TMP}/work" \
	"${VOL_ROOT}/dcrpulse_app-data/dcrd" \
	"${VOL_ROOT}/dcrpulse_app-data/dcrwallet" \
	"${VOL_ROOT}/dcrpulse_dcrlnd-data" \
	"${VOL_ROOT}/dcrpulse_brclientd-data" \
	"${VOL_ROOT}/dcrpulse_dcrdex-data" \
	"${VOL_ROOT}/dcrpulse_tor-data" \
	"${VOL_ROOT}/dcrpulse_dashboard-data"

cat > "${TMP}/bin/docker" <<'PY'
#!/usr/bin/env python3
import os, re, shutil, subprocess, sys, tempfile

args = sys.argv[1:]
if not args or args[0] == "compose":
    sys.exit(0)
if args[0] != "run":
    sys.exit(f"unexpected docker subcommand: {args}")

mounts = []
extra_env = {}
i = 1
while i < len(args):
    a = args[i]
    if a == "--rm":
        i += 1
    elif a == "-v":
        spec = args[i + 1]
        parts = spec.split(":")
        src, dst = parts[0], parts[1]
        ro = len(parts) > 2 and "ro" in parts[2].split(",")
        mounts.append((src, dst, ro))
        i += 2
    elif a == "-e":
        k, v = args[i + 1].split("=", 1)
        extra_env[k] = v
        i += 2
    else:
        break

# args[i] is image ("alpine"); args[i+1:] is container command
cmd = list(args[i + 1:])
croot = tempfile.mkdtemp(dir=os.environ["TMP"])
vol_root = os.environ["VOL_ROOT"]
resolved = []
for src, dst, ro in mounts:
    host_src = src if src.startswith("/") else os.path.join(vol_root, src)
    os.makedirs(host_src, exist_ok=True)
    cdst = croot + dst
    os.makedirs(cdst, exist_ok=True)
    shutil.copytree(host_src, cdst, dirs_exist_ok=True)
    resolved.append((host_src, cdst, ro))

def rewrite(s):
    return re.sub(r'(?<![\w.-])(/(?:backup|app-data|v))(?=/|\b|$)', lambda m: croot + m.group(1), s)

cmd = [rewrite(c) for c in cmd]
env = os.environ.copy()
for k, v in extra_env.items():
    env[k] = rewrite(v)

res = subprocess.run(cmd, env=env)
if res.returncode == 0:
    for host_src, cdst, ro in resolved:
        if ro:
            continue
        for entry in os.listdir(host_src):
            p = os.path.join(host_src, entry)
            if os.path.isdir(p) and not os.path.islink(p):
                shutil.rmtree(p)
            else:
                os.unlink(p)
        if os.path.exists(cdst):
            shutil.copytree(cdst, host_src, dirs_exist_ok=True)
sys.exit(res.returncode)
PY
chmod +x "${TMP}/bin/docker"

printf 'cert-1'    > "${VOL_ROOT}/dcrpulse_app-data/dcrd/rpc.cert"
printf 'wallet-1'  > "${VOL_ROOT}/dcrpulse_app-data/dcrwallet/wallet.db"
printf 'channel-1' > "${VOL_ROOT}/dcrpulse_dcrlnd-data/channel.db"
printf 'br-1'      > "${VOL_ROOT}/dcrpulse_brclientd-data/brclient.db"
printf 'dex-1'     > "${VOL_ROOT}/dcrpulse_dcrdex-data/dexc.db"
printf 'tor-1'     > "${VOL_ROOT}/dcrpulse_tor-data/torrc"
printf 'msig-1'    > "${VOL_ROOT}/dcrpulse_dashboard-data/msig.json"

(
	cd "${TMP}/work"
	PWD="${TMP}/work" PATH="${TMP}/bin:${PATH}" make -f "${REPO_ROOT}/Makefile" backup >/dev/null
)

ARCHIVE=$(ls "${TMP}/work/backups"/app-data-backup-*.tar.gz)

# Simulate make clean (wiping all volumes) plus stale files before restore.
for v in app-data dcrlnd-data brclientd-data dcrdex-data tor-data dashboard-data; do
	rm -rf "${VOL_ROOT}/dcrpulse_${v:?}"/*
	printf 'stale' > "${VOL_ROOT}/dcrpulse_${v}/.stale"
done

(
	cd "${TMP}/work"
	printf 'y\n' | PWD="${TMP}/work" PATH="${TMP}/bin:${PATH}" make -f "${REPO_ROOT}/Makefile" restore BACKUP="${ARCHIVE}" >/dev/null
)

fail=0
check_file() {
	path="${VOL_ROOT}/$1"
	want="$2"
	if [ ! -f "${path}" ]; then
		echo "FAIL: missing restored file $1"
		fail=1
		return
	fi
	got=$(cat "${path}")
	if [ "${got}" != "${want}" ]; then
		echo "FAIL: $1 = '${got}', want '${want}'"
		fail=1
	fi
}

check_file "dcrpulse_app-data/dcrd/rpc.cert" "cert-1"
check_file "dcrpulse_app-data/dcrwallet/wallet.db" "wallet-1"
check_file "dcrpulse_dcrlnd-data/channel.db" "channel-1"
check_file "dcrpulse_brclientd-data/brclient.db" "br-1"
check_file "dcrpulse_dcrdex-data/dexc.db" "dex-1"
check_file "dcrpulse_tor-data/torrc" "tor-1"
check_file "dcrpulse_dashboard-data/msig.json" "msig-1"

for v in app-data dcrlnd-data brclientd-data dcrdex-data tor-data dashboard-data; do
	if [ -e "${VOL_ROOT}/dcrpulse_${v}/.stale" ]; then
		echo "FAIL: restore left stale dotfile in dcrpulse_${v}"
		fail=1
	fi
done

# Verify legacy single-volume archive compatibility in restore.
mkdir -p "${TMP}/legacy/dcrd" "${TMP}/legacy/dcrwallet"
printf 'legacy-cert'   > "${TMP}/legacy/dcrd/rpc.cert"
printf 'legacy-wallet' > "${TMP}/legacy/dcrwallet/wallet.db"
tar czf "${TMP}/work/backups/legacy.tar.gz" -C "${TMP}/legacy" .

(
	cd "${TMP}/work"
	printf 'y\n' | PWD="${TMP}/work" PATH="${TMP}/bin:${PATH}" make -f "${REPO_ROOT}/Makefile" restore BACKUP="${TMP}/work/backups/legacy.tar.gz" >/dev/null
)

check_file "dcrpulse_app-data/dcrd/rpc.cert" "legacy-cert"
check_file "dcrpulse_app-data/dcrwallet/wallet.db" "legacy-wallet"
check_file "dcrpulse_dcrlnd-data/channel.db" "channel-1"
check_file "dcrpulse_dashboard-data/msig.json" "msig-1"

[ "${fail}" = 0 ] && echo "makefile_backup: ok"
exit "${fail}"
