#!/usr/bin/env bash
# Run on a Mac to create the persistent Bijou signing identity and upload it.
# Set REPO=owner/name to select another repository for the GitHub secrets.
set -euo pipefail

NAME="Bijou Release"
REPO="${REPO:-jxu-dev-c/Bijou}"
KEYCHAIN="$HOME/Library/Keychains/login.keychain-db"

identities=$(security find-identity -p codesigning "$KEYCHAIN")
if grep -Fq -- "\"$NAME\"" <<< "$identities"; then
  echo "\"$NAME\" already exists. Export it from Keychain Access" >&2
  echo "(My Certificates > $NAME > Export, as password-protected id.p12) and run:" >&2
  printf '  base64 -i id.p12 | gh secret set SIGNING_CERT_P12 -R %q\n' "$REPO" >&2
  printf '  gh secret set SIGNING_CERT_PASSWORD -R %q\n' "$REPO" >&2
  exit 1
fi

command -v gh >/dev/null || { echo "GitHub CLI (gh) is required" >&2; exit 1; }
umask 077
work=$(mktemp -d "${TMPDIR:-/tmp}/bijou-signing.XXXXXX")
trap 'rm -rf "$work"' EXIT
password=$(/usr/bin/openssl rand -hex 16)

cat > "$work/cert.cnf" <<EOF
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = $NAME
[ext]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
EOF

# The system LibreSSL writes a PKCS#12 format compatible with security import.
/usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 3650 \
  -keyout "$work/key.pem" -out "$work/cert.pem" -config "$work/cert.cnf"
/usr/bin/openssl pkcs12 -export -inkey "$work/key.pem" -in "$work/cert.pem" \
  -name "$NAME" -out "$work/id.p12" -passout "pass:$password"

security import "$work/id.p12" -k "$KEYCHAIN" -P "$password" -T /usr/bin/codesign
base64 -i "$work/id.p12" | gh secret set SIGNING_CERT_P12 -R "$REPO"
printf '%s' "$password" | gh secret set SIGNING_CERT_PASSWORD -R "$REPO"
echo "Imported \"$NAME\" and set SIGNING_CERT_P12 and SIGNING_CERT_PASSWORD on $REPO."
security add-trusted-cert -r trustRoot -p codeSign -k "$KEYCHAIN" "$work/cert.pem"
