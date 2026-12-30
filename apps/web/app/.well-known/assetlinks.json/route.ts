/** Autorise l'application Android à ouvrir les liens de ce site (App Links). */
const DEFAULT_FINGERPRINTS = '';

export const dynamic = 'force-dynamic';

export function GET() {
  const fingerprints = (process.env.ANDROID_CERT_SHA256 || DEFAULT_FINGERPRINTS)
    .split(',').map(f => f.trim().toUpperCase()).filter(Boolean);
  return Response.json(fingerprints.length ? [{
    relation: ['delegate_permission/common.handle_all_urls'],
    target: {namespace: 'android_app', package_name: 'com.bullpay', sha256_cert_fingerprints: fingerprints},
  }] : []);
}
