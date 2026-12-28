# BullPay
Demandes de paiement validées sur le téléphone, liens et catalogues. API Go modulaire, web Next.js, application React Native + Kotlin.

**État : pas prêt pour la production** — voir [le rapport](docs/release/FINAL_READINESS_REPORT.md).

## Démarrer
```bash
pnpm install
pnpm api:dev                      # http://localhost:8080 (mode développement, en mémoire)
pnpm --filter @bullpay/web dev    # http://localhost:3000, clé : bp_test_demo_key_change_me
pnpm --filter @bullpay/mobile start
```
En développement, le code SMS est affiché sur l'écran de connexion. Sans réseau pour les modules Go : `cd apps/api && APP_ENV=development go run -tags nodeps ./cmd/server`.

Avec PostgreSQL et Redis : `docker compose up -d`, puis définir `DATABASE_URL` et `REDIS_URL` (voir `apps/api/.env.example`).

## Vérifier
`cd apps/api && go test ./...` · `pnpm --filter @bullpay/mobile typecheck` · `pnpm --filter @bullpay/web build`. La CI lance le tout sur chaque branche poussée.

## Documentation
[Audit](docs/audit/BULLPAY_AUDIT.md) · [Architecture](docs/architecture/OVERVIEW.md) · [Sécurité](docs/architecture/SECURITY_MODEL.md) · [Décisions à confirmer](docs/product/DECISIONS_A_CONFIRMER.md) · [Signature Android](apps/mobile/android/SIGNING.md)

Déploiement de test (Render + Supabase) : [docs/DEPLOIEMENT_RENDER.md](docs/DEPLOIEMENT_RENDER.md).
