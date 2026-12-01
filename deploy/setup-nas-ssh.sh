#!/usr/bin/env bash
# Install a dedicated SSH key on the staging NAS. SSH prompts for the password.
set -euo pipefail
umask 077

host=${WYRDCOIN_NAS_HOST}
key="$HOME/.ssh/${WYRDCOIN_SSH_KEY}"

if (( $# > 1 )); then
    printf 'Usage: %s [ssh-username]\n' "$0" >&2
    exit 2
fi
username=${1:-}
if [[ -z $username ]]; then
    read -r -p "SSH username for $host: " username
fi
if [[ ! $username =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$ ]]; then
    printf 'Invalid SSH username.\n' >&2
    exit 2
fi
target="$username@$host"

for cmd in ssh ssh-keygen ssh-copy-id; do
    command -v "$cmd" >/dev/null || { printf 'Missing command: %s\n' "$cmd" >&2; exit 1; }
done

if [[ ! -f $key && ! -f $key.pub ]]; then
    mkdir -p -- "$HOME/.ssh"
    ssh-keygen -t ed25519 -C "wyrdcoin-staging@$host" -f "$key"
fi
if [[ ! -f $key || ! -f $key.pub ]]; then
    printf 'Expected both %s and %s.pub; refusing to overwrite either.\n' "$key" "$key" >&2
    exit 1
fi

# Require the known host key; do not send a password to an unverified host.
ssh-copy-id -i "$key.pub" -o StrictHostKeyChecking=yes "$target"

# Verify that the newly installed identity works without an account password.
ssh -i "$key" -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
    -o PreferredAuthentications=publickey "$target" 'true'
printf 'Key access verified. Connect with:\n  ssh -i %q -o IdentitiesOnly=yes %q\n' "$key" "$target"
