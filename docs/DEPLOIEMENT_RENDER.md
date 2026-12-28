# Déploiement de test : Render + Supabase

`render.yaml` décrit deux services : `bullpay-api` (Go, Docker) et `bullpay-web`
(les pages que voit l'acheteur). Dans Render : **New > Blueprint**, choisissez le
dépôt et la branche `refonte/modulaire`.

## Variables de `bullpay-api`

| Variable | Valeur |
|---|---|
| `DATABASE_URL` | Supabase > Connect > *Transaction pooler* (port 6543). Encodez les caractères spéciaux du mot de passe (`@` = `%40`, `#` = `%23`). |
| `PUBLIC_WEB_BASE_URL` | adresse de `bullpay-web`, par ex. `https://bullpay-web.onrender.com` |
| `RESEND_API_KEY` | clé Resend (`re_…`) |
| `EMAIL_FROM` | adresse d'un domaine vérifié dans Resend (Domains) |
| `SUPABASE_URL` | `https://<projet>.supabase.co` |
| `SUPABASE_SERVICE_ROLE_KEY` | la clé `sb_secret_…` (orthographe exacte, avec `KEY`) |

`APP_ENV=staging`, `APP_SECRET`, `ADMIN_API_KEY` et `TRUST_PROXY` sont posés par
`render.yaml`. Si vous créez le service à la main, ajoutez-les (`APP_SECRET` :
32 caractères ou plus).

Inutiles : `DIRECT_URL`, `GOOGLE_*`, `api_key`, `MAILERSEND_API_KEY`. Ne définissez
pas cette dernière : elle serait utilisée à la place de Resend.

## Variable de `bullpay-web`

`NEXT_PUBLIC_API_URL` = adresse de `bullpay-api`. Elle est lue à la
compilation : après un changement, relancez un déploiement.

## Vérifier

1. `https://<api>/healthz` répond `{"status":"ok","storage":"postgres"}`.
2. `https://<api>/v1/auth/channels` répond `{"email":true,"sms":false}`.
3. Dans l'application, saisissez l'adresse de l'API sur l'écran de connexion,
   puis demandez le code par e-mail.

Pour intégrer l'adresse à l'APK, créez la variable de dépôt GitHub
`BULLPAY_API_URL` puis relancez la CI.

## Mode `staging`

- Sécurisé comme la production ; seul le **simulateur de paiement** est permis.
  Aucun argent ne circule.
- Le code par e-mail **ne prouve pas** que le numéro appartient à la personne.
  Données de test seulement ; désactivé par défaut en production.
- Offre gratuite Render : le service s'endort après une période sans visite, la
  première requête est alors lente et les tâches de fond sont en pause.
- La table est protégée par *Row Level Security* : elle n'est pas lisible par
  l'API publique de Supabase.
