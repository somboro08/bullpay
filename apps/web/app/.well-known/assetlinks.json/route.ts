/** Autorise l'application Android à ouvrir les liens de ce site (App Links). */
// Clé de l'APK de test produit par la CI (information publique).
const DEFAULT_FINGERPRINTS = '5F:16:65:B4:B1:03:8D:FA:E8:10:D1:3D:74:A9:FC:35:84:EE:91:5C:71:54:E8:FC:47:AC:E7:FF:D1:64:2C:0A';

export const dynamic = 'force-dynamic';

export function GET() {
  const fingerprints = (process.env.ANDROID_CERT_SHA256 || DEFAULT_FINGERPRINTS)
    .split(',').map(f => f.trim().toUpperCase()).filter(Boolean);
  return Response.json(fingerprints.length ? [{
    relation: ['delegate_permission/common.handle_all_urls'],
    target: {namespace: 'android_app', package_name: 'com.bullpay', sha256_cert_fingerprints: fingerprints},
  }] : []);
}
