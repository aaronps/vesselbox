#!/bin/bash
# Copyright 2026 Aaron Perez Sanchez <aaronperezsanchez@hotmail.com>
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Functional tests for vesselbox-setup. Runs a copy with /tenant,
# vesselbox-disk.sh and the /mnt clone mountpoint redirected into a temp
# workdir, plus a crane stub.
# Usage: tests/test-vesselbox-setup.sh [path-to-vesselbox-setup]
set -u

REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
SRC_SCRIPT=${1:-$REPO_ROOT/src/scripts/vesselbox-setup}
[ -f "$SRC_SCRIPT" ] || { echo "Script under test not found: $SRC_SCRIPT" >&2; exit 1; }

WORK=$(mktemp -d /tmp/vesselbox-setup-test.XXXXXX)
trap 'rm -rf "$WORK"' EXIT

SCRIPT=$WORK/vesselbox-setup
TENANT=$WORK/tenant

mkdir -p "$WORK/bin" "$WORK/bin2" "$WORK/fixture" "$WORK/empty-src" "$WORK/mnt"

# --- test copy of the script: redirect /tenant, /config, helpers, template and /mnt ---
sed -e "s|VOLUME_DIR=/tenant|VOLUME_DIR=$TENANT|" \
    -e "s|CONFIG_DIR=/config|CONFIG_DIR=$WORK/config|" \
    -e "s|USER_DATA_TEMPLATE=/usr/share/vesselbox/user-data.tpl|USER_DATA_TEMPLATE=$REPO_ROOT/docker/vesselbox/user-data.yaml|" \
    -e "s|/usr/local/sbin/vesselbox-disk.sh|$WORK/bin/vesselbox-disk.sh|" \
    -e "s|/usr/local/sbin/entrypoint.sh|$WORK/bin/entrypoint.sh|" \
    -e "s|/mnt|$WORK/mnt|g" \
    "$SRC_SCRIPT" > "$SCRIPT"
chmod +x "$SCRIPT"

# --- stubs ---

cat > "$WORK/bin/crane" <<'EOF'
#!/bin/bash
# crane stub: emits a tar of $CRANE_FIXTURE; CRANE_FAIL makes it exit 1 after
# the output (pipefail test), CRANE_FAIL_EARLY exits before any output
if [ -n "${CRANE_FAIL_EARLY:-}" ]; then
    echo "stub: failing early" >&2
    exit 1
fi
tar -cf - -C "${CRANE_FIXTURE:?}" .
if [ -n "${CRANE_FAIL:-}" ]; then
    echo "stub: failing after output" >&2
    exit 1
fi
exit 0
EOF

cat > "$WORK/bin/vesselbox-disk.sh" <<EOF
#!/bin/bash
# vesselbox-disk.sh stub: simulates a mount by copying contents
set -e
DISK=\$1
TARGET=\$2
[ -e "\$DISK" ] || { echo "vesselbox-disk stub: \$DISK does not exist"; exit 1; }
mkdir -p "\$TARGET"
if [ -d "\$DISK" ]; then
    cp -a "\$DISK"/. "\$TARGET"/
else
    cp "\$DISK" "\$TARGET/.disk-content"
fi
EOF

cat > "$WORK/bin2/du" <<'EOF'
#!/bin/sh
# du stub: reports an enormous size to force the space refusal
echo 999999999
EOF

cat > "$WORK/bin/chroot-io" <<'EOF'
#!/bin/bash
set -e
root=$1
cmd=$2
target=$3
case $cmd in
    isdir) test -d "$root$target" ;;
    read) cat "$root$target" ;;
    write) cat > "$root$target" ;;
    *) exit 2 ;;
esac
EOF

cat > "$WORK/bin/entrypoint.sh" <<'EOF'
#!/bin/bash
echo "entrypoint started"
EOF

chmod +x "$WORK/bin/crane" "$WORK/bin/vesselbox-disk.sh" "$WORK/bin/chroot-io" "$WORK/bin2/du" "$WORK/bin/entrypoint.sh"
export PATH="$WORK/bin:$PATH"

# The default user-data template needs credentials unless /config/user-data exists.
unset VESSELBOX_USER VESSELBOX_PASSWORD VESSELBOX_ROOT_PASSWORD VESSELBOX_SUDO_NOPASSWD
export VESSELBOX_SSH_KEY="ssh-ed25519 AAAATEST"

# --- fixtures ---
mkdir -p "$WORK/fixture/var/lib/cloud/seed/nocloud"
echo hello > "$WORK/fixture/hello.txt"
tar -cf "$WORK/rootfs.tar" -C "$WORK/fixture" .
echo img > "$WORK/image.tar"
mkdir -p "$WORK/src"
echo a > "$WORK/src/a.txt"
echo b > "$WORK/src/b.txt"
mkdir -p "$WORK/disk-src"
echo d > "$WORK/disk-src/old.txt"
echo i > "$WORK/disk.img"
mkfifo "$WORK/fifo-src"

# --- helpers ---

fresh_empty()     { rm -rf "$TENANT"; mkdir -p "$TENANT"; }
fresh_data()      { rm -rf "$TENANT"; mkdir -p "$TENANT"; echo old > "$TENANT/old.txt"; }
fresh_lostfound() { rm -rf "$TENANT"; mkdir -p "$TENANT/lost+found"; }
fresh_mnt()       { rm -rf "$WORK/mnt"; mkdir -p "$WORK/mnt"; }

PASS=0; FAIL=0

t() { # t NAME WANT_RC WANT_LASTLINE_SUBSTR CMD...
    local name=$1 want_rc=$2 want_msg=$3
    shift 3
    local out rc last
    out=$("$@" 2>&1); rc=$?
    last=$(tail -n1 <<<"$out")
    if [ "$rc" = "$want_rc" ] && grep -qF -- "$want_msg" <<<"$last"; then
        PASS=$((PASS+1)); echo "ok   $name"
    else
        FAIL=$((FAIL+1))
        echo "FAIL $name (rc=$rc, want rc=$want_rc)"
        echo "     last line: [$last]"
        echo "     want:      [$want_msg]"
        tail -n4 <<<"$out" | sed 's/^/     | /'
    fi
}

assert() { # assert NAME CONDITION_CMD... (condition must succeed)
    local name=$1; shift
    if "$@"; then
        PASS=$((PASS+1)); echo "ok   $name"
    else
        FAIL=$((FAIL+1)); echo "FAIL $name (condition: $*)"
    fi
}

SB=$SCRIPT

# --- sanity of bash features used ---
argc=$(bash -c 'a=(); set -- "${a[@]}"; echo $#')
assert "empty array expands to zero args" test "$argc" = 0

# --- P0/P1: parse & intent ---

fresh_data
t "no args -> missing command" 1 "Missing command" "$SB"

fresh_data
t "two commands refused" 1 "Multiple commands given" "$SB" init reinit

fresh_data
t "two sources refused" 1 "Incompatible arguments" "$SB" init --registry=a --image=b

fresh_data
t "unknown option refused" 1 "Unknown argument: --bogus" "$SB" init --registry=a --bogus

fresh_data
t "unknown command refused" 1 "Unknown argument: foo" "$SB" foo --registry=a

fresh_data
t "command in defaults refused" 1 "holds options only" \
    env VESSELBOX_SETUP="init" "$SB" reinit --registry=a

fresh_data
t "source in defaults + source on CLI refused" 1 "Incompatible arguments" \
    env VESSELBOX_SETUP="--registry=a" "$SB" init --image=b

fresh_data
t "two sources in defaults refused" 1 "Incompatible arguments" \
    env VESSELBOX_SETUP="--registry=a --registry=b" "$SB" reinit

fresh_data
t "missing fill source refused" 1 "requires a source" "$SB" init

fresh_data
t "clone without --clone-source refused" 1 "requires --clone-source=PATH" "$SB" clone

fresh_data
t "clone with wrong source kind refused" 1 "requires --clone-source=PATH" "$SB" clone --registry=a

fresh_data
t "empty option value refused" 1 "Empty value for --registry" "$SB" init --registry=

out=$("$SB" --help 2>&1); rc=$?
assert "--help exits 0" test "$rc" = 0
assert "--help prints usage" sh -c "echo '$out' | grep -q 'Usage:'"

# --- P3: storage resolution ---

rm -rf "$TENANT"
t "missing storage refused" 1 "missing or not a directory" \
    env PATH="$WORK/bin:$PATH" "$SB" init --registry=a

fresh_data
t "VESSELBOX_DISK refused" 1 "VESSELBOX_DISK is no longer supported" \
    env PATH="$WORK/bin:$PATH" VESSELBOX_DISK=/disk.img "$SB" init --registry=a
t "empty VESSELBOX_DISK refused" 1 "VESSELBOX_DISK is no longer supported" \
    env PATH="$WORK/bin:$PATH" VESSELBOX_DISK= "$SB" init --registry=a

mkdir -p "$WORK/config"
t "clone source cannot be tenant disk image" 1 "Clone source cannot be $WORK/config/disk.img" \
    env PATH="$WORK/bin:$PATH" "$SB" reclone --clone-source=$WORK/config/disk.img

echo d > "$WORK/config/disk.img"
fresh_data
t "disk mounted before state check (init refuses mounted content)" 1 "has data" \
    env PATH="$WORK/bin:$PATH" "$SB" init --registry=a
assert "disk content written to tenant" test -f "$TENANT/.disk-content"

rm -f "$WORK/config/disk.img"
mkdir -p "$WORK/config/disk.img"
t "non-file tenant disk refused" 1 "is not a regular file" \
    env PATH="$WORK/bin:$PATH" "$SB" reinit --registry=a
rm -rf "$WORK/config/disk.img"

# --- P4: state validation ---

fresh_data
t "init on non-empty target refused" 1 'ensure it is stopped and use `reinit` to wipe and init.' \
    "$SB" init --registry=a
assert "refused init leaves target untouched" test -f "$TENANT/old.txt"

fresh_data
t "clone on non-empty target refused" 1 'ensure it is stopped and use `reclone` to wipe and clone.' \
    "$SB" clone --clone-source=$WORK/src
assert "refused clone leaves target untouched" test -f "$TENANT/old.txt"

fresh_data
t "fill source file missing refused" 1 "Fill source $WORK/nonexistent.tar does not exist" \
    "$SB" reinit --rootfs=$WORK/nonexistent.tar
assert "missing fill source leaves target untouched" test -f "$TENANT/old.txt"

fresh_empty; mkdir -p "$TENANT/sub"; echo x > "$TENANT/sub/x"
t "clone source inside target refused" 1 "is or overlaps the target" \
    "$SB" reclone --clone-source=$TENANT/sub

fresh_data
t "clone source equal to target refused" 1 "is or overlaps the target" \
    "$SB" reclone --clone-source=$TENANT

fresh_data
t "target inside clone source refused" 1 "is or overlaps the target" \
    "$SB" reclone --clone-source=$WORK

fresh_mnt
fresh_empty
t "clone source empty refused" 1 "is empty, nothing to duplicate" \
    env PATH="$WORK/bin:$PATH" "$SB" clone --clone-source=$WORK/empty-src

fresh_mnt
fresh_data
t "clone source invalid form refused (fifo)" 1 "not a valid source form" \
    env PATH="$WORK/bin:$PATH" "$SB" reclone --clone-source=$WORK/fifo-src
assert "invalid source form leaves target untouched" test -f "$TENANT/old.txt"

fresh_mnt
fresh_data
t "insufficient space refused before destruction" 1 "Not enough space on" \
    env PATH="$WORK/bin2:$WORK/bin:$PATH" "$SB" reclone --clone-source=$WORK/src
assert "space refusal leaves target untouched" test -f "$TENANT/old.txt"

# --- P5/P6: destruction, provisioning ---

fresh_mnt
fresh_data
t "reinit happy path" 0 "Done." \
    env PATH="$WORK/bin:$PATH" CRANE_FIXTURE=$WORK/fixture "$SB" reinit --registry=myreg/img:1
assert "reinit wiped old data" test ! -e "$TENANT/old.txt"
assert "reinit extracted fixture" test -f "$TENANT/hello.txt"

fresh_mnt
fresh_data
t "failed crane mid-provision reported" 1 "Provisioning failed; environment incomplete; run reinit to reset and retry" \
    env PATH="$WORK/bin:$PATH" CRANE_FIXTURE=$WORK/fixture CRANE_FAIL=1 "$SB" reinit --registry=myreg/img:1

fresh_mnt
fresh_data
t "rootfs fill happy path" 0 "Done." "$SB" reinit --rootfs=$WORK/rootfs.tar
assert "rootfs fill extracted fixture" test -f "$TENANT/hello.txt"

fresh_mnt
fresh_empty
t "image fill happy path" 0 "Done." \
    env PATH="$WORK/bin:$PATH" CRANE_FIXTURE=$WORK/fixture "$SB" init --image=$WORK/image.tar
assert "image fill extracted fixture" test -f "$TENANT/hello.txt"

fresh_mnt
fresh_data
out=$(env PATH="$WORK/bin:$PATH" CRANE_FIXTURE=$WORK/fixture "$SB" overwrite --registry=a 2>&1)
assert "overwrite warns" sh -c "echo '$out' | grep -q 'mixed content can produce a broken environment'"
assert "overwrite kept old data" test -f "$TENANT/old.txt"
assert "overwrite extracted fixture" test -f "$TENANT/hello.txt"

fresh_mnt
fresh_lostfound
t "init on lost+found-only target fills" 0 "Done." \
    env PATH="$WORK/bin:$PATH" CRANE_FIXTURE=$WORK/fixture "$SB" init --registry=a
assert "init removed lone lost+found" test ! -e "$TENANT/lost+found"
assert "init extracted fixture" test -f "$TENANT/hello.txt"

fresh_mnt
fresh_lostfound
t "reinit on lost+found-only target is valid" 0 "Done." \
    env PATH="$WORK/bin:$PATH" CRANE_FIXTURE=$WORK/fixture "$SB" reinit --registry=a

fresh_mnt
fresh_empty
t "clone happy path" 0 "Done." "$SB" clone --clone-source=$WORK/src
assert "clone copied source" test -f "$TENANT/a.txt" -a -f "$TENANT/b.txt"

fresh_mnt
fresh_data
t "reclone happy path" 0 "Done." "$SB" reclone --clone-source=$WORK/src
assert "reclone wiped old data" test ! -e "$TENANT/old.txt"
assert "reclone copied source" test -f "$TENANT/a.txt"

fresh_mnt
fresh_empty
cp "$WORK/disk.img" "$WORK/config/disk.img"
out=$(env PATH="$WORK/bin:$PATH" "$SB" reclone --clone-source=$WORK/src 2>&1)
assert "reclone with tenant disk fills source" \
    sh -c "echo '$out' | grep -q 'Done.' && test -f '$TENANT/a.txt' && test ! -e '$TENANT/old.txt' && test ! -e '$TENANT/.disk-content'"
rm -f "$WORK/config/disk.img"

echo ""
echo "passed: $PASS, failed: $FAIL"
[ "$FAIL" -eq 0 ]
