# Contrats d'API
Référence : `packages/openapi/openapi.yaml`, générée par `scripts/gen-openapi.py` et comparée aux routes par un test.
- Marchand : `X-API-Key` (serveur uniquement) ou session de son propriétaire.
- Utilisateur : `Authorization: Bearer` (accès 15 min, rafraîchissement à usage unique).
- Erreurs : `{"error": "...", "code": "..."}`.
- `Idempotency-Key` sur la création d'une demande.
- Webhooks signés `X-Bullpay-Signature: t=…,v1=HMAC-SHA256`. La preuve d'un paiement est le webhook ou la lecture serveur, jamais l'écran du téléphone.

**Ruptures** : `/confirm`, `/reject`, `/devices/register` et `/customers/{ref}/activity` anonymes n'existent plus ; la preuve s'appelle `signature`.
