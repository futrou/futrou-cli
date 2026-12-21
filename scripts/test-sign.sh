#!/bin/bash
# Tests scripts/sign.sh with a throwaway key: it signs, writes SHA256SUMS, and
# its output has no trust warning. Never touches the real release key.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
work=$(mktemp -d)
chmod 700 "$work"
trap 'gpgconf --homedir "$work/gnupg" --kill gpg-agent >/dev/null 2>&1 || true; rm -rf "$work"' EXIT

mkdir -p "$work/gnupg" "$work/dist"
chmod 700 "$work/gnupg"
echo binary > "$work/dist/futrou-linux-amd64"
echo script > "$work/dist/install.sh"

gpg --homedir "$work/gnupg" --batch --quiet --passphrase '' --quick-generate-key "Test <test@example.com>" ed25519 sign never
key=$(gpg --homedir "$work/gnupg" --armor --export-secret-keys | base64 -w0)

failures=0
check() { # description, command...
  local description=$1
  shift
  if "$@"; then echo "ok   $description"; else echo "FAIL $description"; failures=$((failures + 1)); fi
}

output=$(DIST_DIR="$work/dist" GPG_PRIVATE_KEY_BASE64="$key" "$root/scripts/sign.sh" 2>&1) || { echo "$output"; echo "FAIL sign.sh exited with an error"; exit 1; }

check "signs every file" test -f "$work/dist/futrou-linux-amd64.asc" -a -f "$work/dist/install.sh.asc"
check "writes a signed SHA256SUMS" test -f "$work/dist/SHA256SUMS" -a -f "$work/dist/SHA256SUMS.asc"
check "reports a good signature" grep -q "Good signature" <<<"$output"
check "no trust warning" bash -c '! grep -q "not certified" <<<"$1"' _ "$output"

[ "$failures" -eq 0 ] || { echo "$output"; exit 1; }
