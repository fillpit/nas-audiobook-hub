#!/bin/sh
set -e

PUID="${PUID:-99}"
PGID="${PGID:-100}"
UMASK="${UMASK:-022}"
DATA_DIR="${DATA_DIR:-/data}"
BOOK_DIR="${BOOK_DIR:-/audiobooks}"
PODCAST_DIR="${PODCAST_DIR:-/podcasts}"
DOWNLOAD_DIR="${DOWNLOAD_DIR:-/downloads}"

case "${PUID}" in
    ''|*[!0-9]*)
        echo "[entrypoint] ERROR: PUID must be a non-negative integer, got '${PUID}'" >&2
        exit 1
        ;;
esac

case "${PGID}" in
    ''|*[!0-9]*)
        echo "[entrypoint] ERROR: PGID must be a non-negative integer, got '${PGID}'" >&2
        exit 1
        ;;
esac

case "${UMASK}" in
    [0-7][0-7][0-7]|[0-7][0-7][0-7][0-7])
        ;;
    *)
        echo "[entrypoint] ERROR: UMASK must be a 3- or 4-digit octal value (e.g. 022, 002), got '${UMASK}'" >&2
        exit 1
        ;;
esac

umask "${UMASK}"

if [ "$#" -eq 0 ]; then
    set -- /usr/local/bin/storyhub
fi

CURRENT_UID="$(id -u)"
CURRENT_GID="$(id -g)"

if [ "${CURRENT_UID}" -ne 0 ]; then
    echo "[entrypoint] Running as non-root uid=${CURRENT_UID} gid=${CURRENT_GID} (skipping PUID/PGID switch), umask=${UMASK}"
    exec "$@"
fi

mkdir -p "${DATA_DIR}"
chown -R "${PUID}:${PGID}" "${DATA_DIR}"

if [ ! -d "${BOOK_DIR}" ]; then
    mkdir -p "${BOOK_DIR}"
    chown "${PUID}:${PGID}" "${BOOK_DIR}"
fi

if ! su-exec "${PUID}:${PGID}" test -w "${BOOK_DIR}"; then
    STAT_INFO="$(stat -c '%u:%g %a' "${BOOK_DIR}" 2>/dev/null || echo 'unknown')"
    echo "[entrypoint] WARNING: BOOK_DIR (${BOOK_DIR}) is not writable by ${PUID}:${PGID} (current owner/mode: ${STAT_INFO})." >&2
elif [ -d "${BOOK_DIR}/.trash" ] && ! su-exec "${PUID}:${PGID}" test -w "${BOOK_DIR}/.trash"; then
    STAT_INFO="$(stat -c '%u:%g %a' "${BOOK_DIR}/.trash" 2>/dev/null || echo 'unknown')"
    echo "[entrypoint] WARNING: BOOK_DIR trash (${BOOK_DIR}/.trash) is not writable by ${PUID}:${PGID} (current owner/mode: ${STAT_INFO})." >&2
fi

if [ ! -d "${PODCAST_DIR}" ]; then
    mkdir -p "${PODCAST_DIR}"
    chown "${PUID}:${PGID}" "${PODCAST_DIR}"
fi

if ! su-exec "${PUID}:${PGID}" test -w "${PODCAST_DIR}"; then
    STAT_INFO="$(stat -c '%u:%g %a' "${PODCAST_DIR}" 2>/dev/null || echo 'unknown')"
    echo "[entrypoint] WARNING: PODCAST_DIR (${PODCAST_DIR}) is not writable by ${PUID}:${PGID} (current owner/mode: ${STAT_INFO})." >&2
fi

if [ ! -d "${DOWNLOAD_DIR}" ]; then
    mkdir -p "${DOWNLOAD_DIR}"
    chown "${PUID}:${PGID}" "${DOWNLOAD_DIR}"
fi

if ! su-exec "${PUID}:${PGID}" test -r "${DOWNLOAD_DIR}"; then
    STAT_INFO="$(stat -c '%u:%g %a' "${DOWNLOAD_DIR}" 2>/dev/null || echo 'unknown')"
    echo "[entrypoint] WARNING: DOWNLOAD_DIR (${DOWNLOAD_DIR}) is not readable by ${PUID}:${PGID} (current owner/mode: ${STAT_INFO})." >&2
fi

if [ "${PUID}" -ne 0 ] && [ "${HOME:-/root}" = "/root" ]; then
    export HOME="${DATA_DIR}"
fi

echo "[entrypoint] Starting StoryHub with uid=${PUID} gid=${PGID} umask=${UMASK}"

if [ "${PUID}" -eq 0 ] && [ "${PGID}" -eq 0 ]; then
    exec "$@"
fi

exec su-exec "${PUID}:${PGID}" "$@"
