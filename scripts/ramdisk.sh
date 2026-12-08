#!/bin/sh
set -eu

usage() {
    echo "usage: $0 [-s <MiB: 1-1024>] -- <command> [args...]" >&2
    exit 2
}
size=1024
if [ "${1-}" = -s ]; then
    [ "$#" -ge 2 ] || usage
    size=$2
    shift 2
fi
case "$size" in ''|*[!0-9]*) usage ;; esac
[ "$size" -gt 0 ] && [ "$size" -le 1024 ] || usage
size=$(printf '%s\n' "$size" | sed 's/^0*//')
[ "${1-}" = -- ] || usage
shift
[ "$#" -gt 0 ] || usage
dev='' dir='' before=''
written_bytes() {
    ioreg -r -c IOBlockStorageDriver -l -w 0 | awk -v disk="${dev#/dev/}" '
        /<class IOBlockStorageDriver,/ { bytes = "" }
        /"Statistics" = / && /"Bytes \(Write\)"=/ {
            bytes = $0
            sub(/.*"Bytes \(Write\)"=/, "", bytes)
            sub(/[,}].*/, "", bytes)
        }
        index($0, "\"BSD Name\" = \"" disk "\"") { print bytes; exit }
    '
}
cleanup() {
    status=$?
    trap - 0
    trap '' INT TERM
    set +e
    if [ -n "$dir" ]; then
        if [ -n "$dev" ]; then df -kP "$dir" | awk 'NR == 2 { print $3 }'
        else du -sk "$dir" | awk '{ print $1 }'; fi |
            awk '{ printf "ramdisk: bytes still used: %.0f\n", $1 * 1024 }' >&2
    fi
    if [ -n "$dev" ]; then
        diskutil unmountDisk "$dev" >&2
        after=$(written_bytes)
        if [ -n "$before" ] && [ -n "$after" ]; then
            echo "ramdisk: bytes written: $((after - before))" >&2
        else
            echo "ramdisk: bytes written: unavailable (device counter missing)" >&2
        fi
        hdiutil detach "$dev" >&2 || hdiutil detach -force "$dev" >&2
    elif [ -n "$dir" ]; then
        echo "ramdisk: bytes written: unavailable (tmpfs has no directory I/O counter)" >&2
        find "$dir" -depth -delete
    fi
    exit "$status"
}
trap cleanup 0
trap 'exit 130' INT
trap 'exit 143' TERM
case "$(uname -s)" in
    Darwin)
        dev=$(hdiutil attach -nomount "ram://$((size * 2048))")
        dev=$(echo "$dev" | awk 'NR == 1 { print $1 }')
        [ -n "$dev" ] || exit 1
        name=pbl-ramdisk-$$
        [ ! -e "/Volumes/$name" ] || exit 1
        diskutil erasevolume APFS "$name" "$dev" >&2
        dir=/Volumes/$name
        before=$(written_bytes)
        [ -n "$before" ] || { echo "ramdisk: device write counter unavailable" >&2; exit 1; }
        ;;
    Linux)
        [ -d /dev/shm ] || { echo "ramdisk: /dev/shm is required" >&2; exit 1; }
        dir=$(mktemp -d /dev/shm/pbl-ramdisk.XXXXXX)
        ;;
    *) echo "ramdisk: unsupported operating system" >&2; exit 1 ;;
esac
TMPDIR=$dir GOTMPDIR=$dir "$@"
