#!/usr/bin/env bash
# Copy a completed bundle to the NAS. Does not run Docker or change services.
set -euo pipefail

if (( $# != 2 )) || [[ ! -d $1 || ! $2 =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$ ]]; then
    printf 'Usage: %s /path/to/bundle nas-ssh-username\n' "$0" >&2
    exit 2
fi
bundle=$1
host="$2@${WYRDCOIN_NAS_HOST}"
key=${WYRDCOIN_SSH_KEY:-"$HOME/.ssh/${WYRDCOIN_SSH_KEY}"}
files=(compose.yaml release.env BUILD_INFO images.tar.gz SHA256SUMS)

read -r release_line < "$bundle/release.env"
if [[ ! $release_line =~ ^WYRDCOIN_RELEASE=([0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}-[a-f0-9]{12})$ ]]; then
    printf 'Invalid bundle release tag.\n' >&2
    exit 1
fi
release=${BASH_REMATCH[1]}
(cd "$bundle" && sha256sum -c SHA256SUMS)

tar -cf - -C "$bundle" "${files[@]}" | ssh -T -i "$key" \
    -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes \
    "$host" "
    set -eu
    umask 077
    dest=\"\$HOME/wyrdcoin-staging-$release\"
    tmp=\$(mktemp -d \"\$HOME/.wyrdcoin-upload.XXXXXX\")
    trap 'rm -rf -- \"\$tmp\"' 0
    cd \"\$tmp\"
    tar -xf -
    sha256sum -c SHA256SUMS
    mkdir \"\$dest\"
    mv compose.yaml release.env BUILD_INFO images.tar.gz SHA256SUMS \"\$dest/\"
    printf 'Uploaded: %s\n' \"\$dest\"
"
