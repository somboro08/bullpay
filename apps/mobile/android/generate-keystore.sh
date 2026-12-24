#!/usr/bin/env bash
set -euo pipefail

# Génère un keystore Android (PKCS12) et affiche ses empreintes SHA-1 et SHA-256.
# Usage :
#   ./generate-keystore.sh debug    # keystore de dev local
#   ./generate-keystore.sh release  # keystore de production (mot de passe demandé / env)

MODE="${1:-debug}"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
APP_DIR="${SCRIPT_DIR}/app"

if [[ "${MODE}" == "release" ]]; then
  OUT_FILE="${APP_DIR}/bullpay-release.keystore"
  ALIAS="bullpay-release"
  STORE_PASS="${BULLPAY_STORE_PASSWORD:-}"
  if [[ -z "${STORE_PASS}" ]]; then
    read -r -s -p "Mot de passe du keystore release : " STORE_PASS
    echo
  fi
  DNAME="${BULLPAY_CERT_DNAME:-CN=Bullpay, OU=Mobile, O=Bullpay, L=Cotonou, ST=Littoral, C=BJ}"
else
  OUT_FILE="${APP_DIR}/bullpay-debug.keystore"
  ALIAS="bullpay-debug"
  STORE_PASS="${BULLPAY_STORE_PASSWORD:-bullpay_debug_pass}"
  DNAME="CN=Bullpay Debug, OU=Mobile, O=Bullpay, L=Cotonou, ST=Littoral, C=BJ"
fi

if [[ -f "${OUT_FILE}" ]]; then
  echo "Keystore existant : ${OUT_FILE}"
else
  keytool -genkeypair -v \
    -storetype PKCS12 \
    -keystore "${OUT_FILE}" \
    -alias "${ALIAS}" \
    -keyalg RSA \
    -keysize 2048 \
    -validity 10000 \
    -storepass "${STORE_PASS}" \
    -keypass "${STORE_PASS}" \
    -dname "${DNAME}"
fi

echo
echo "=== Empreintes du certificat (${ALIAS}) ==="
keytool -list -v \
  -keystore "${OUT_FILE}" \
  -alias "${ALIAS}" \
  -storepass "${STORE_PASS}" | grep -E "Alias name:|Owner:|Valid from:|SHA1:|SHA256:"
