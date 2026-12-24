# Bullpay — Monorepo (Go + React Native / Kotlin + Next.js + OpenAPI)

Ce monorepo pose la base de votre plateforme de paiement par **notification heads-up + modal flottant natif** (même technique que GitHub Mobile *Authentication Request*, sans `SYSTEM_ALERT_WINDOW`).

## Architecture

```text
bullpay/
├── docker-compose.yml              # PostgreSQL 16 + Redis 7 (dev local)
├── packages/
│   ├── openapi/openapi.yaml        # Source unique de vérité (génération SDK PHP/Python/Go/Java…)
│   └── sdk-js/                     # SDK partenaire léger TypeScript (@bullpay/pay-js)
└── apps/
    ├── api/                        # Backend Go 1.24 (sessions, idempotence, push FCM, webhooks HMAC)
    │   ├── migrations/001_init.sql # Schéma PostgreSQL (double-entry ledger)
    │   └── internal/
    │       ├── payments/           # Domaine + machine à états + code à 2 chiffres
    │       ├── push/               # Dispatcher FCM HTTP v1 (dry-run log en dev)
    │       ├── webhooks/           # Signature HMAC-SHA256 + retry exponentiel
    │       └── httpapi/            # API REST + /.well-known/assetlinks.json & AASA
    ├── mobile/                     # React Native (TypeScript) + modules natifs
    │   ├── android/.../com/bullpay/
    │   │   ├── PushMessagingService.kt   # Bannière heads-up haute priorité
    │   │   └── PaymentModalActivity.kt   # Modal transparent isolé (singleInstance + finish())
    │   └── ios/NotificationViewController.swift  # UNNotificationContentExtension (équivalent iOS)
    └── web/                        # Next.js (App Router)
        ├── app/p/[id]/page.tsx     # Fallback universel pour Facebook/Instagram/TikTok
        └── app/dashboard/page.tsx  # Dashboard marchand de démo
```

## Démarrage rapide (Backend Go)

```bash
cd apps/api
go test -v ./...
go run ./cmd/server
```

L'API démarre sur `http://localhost:8080` avec la clé de démo `bp_test_demo_key_change_me`.

## Tester le flux Push-to-Pay en local (sans Firebase)

```bash
# 1. Enregistrer un appareil utilisateur
curl -X POST http://localhost:8080/v1/devices/register \
  -H 'Content-Type: application/json' \
  -d '{"customer_ref":"+2290102030405","platform":"android","push_token":"fcm_demo"}'

# 2. Déclencher une demande de paiement (avec code à 2 chiffres façon GitHub)
curl -X POST http://localhost:8080/v1/payments/requests \
  -H 'Content-Type: application/json' \
  -H 'X-API-Key: bp_test_demo_key_change_me' \
  -H 'Idempotency-Key: demo_001' \
  -d '{
    "amount_minor": 5000,
    "currency": "XOF",
    "merchant_ref": "order_1",
    "description": "Commande Boutique Soleil",
    "customer_ref": "+2290102030405",
    "require_digits_match": true
  }'
```

## Générer les SDK multi-langages depuis OpenAPI

À partir de `packages/openapi/openapi.yaml` (avec `openapi-generator-cli`, Speakeasy ou Fern) :

```bash
# Exemple PHP (Laravel / WooCommerce)
npx @openapitools/openapi-generator-cli generate \
  -i packages/openapi/openapi.yaml -g php -o sdks/php

# Exemple Python
npx @openapitools/openapi-generator-cli generate \
  -i packages/openapi/openapi.yaml -g python -o sdks/python

# Exemple Go
npx @openapitools/openapi-generator-cli generate \
  -i packages/openapi/openapi.yaml -g go -o sdks/go
```

## Prochaines étapes vers la production

1. Brancher `apps/api/internal/payments` sur **PostgreSQL** (`pgx`) avec `migrations/001_init.sql` et écritures `ledger_entries` en partie double.
2. Ajouter **Redis** pour les files de webhooks durables, le rate-limiting et l'expiration automatique.
3. Configurer `FCM_PROJECT_ID` et un token OAuth2 de compte de service Firebase (et APNs HTTP/2 pour iOS).
4. Ajouter `androidx.biometric.BiometricPrompt` + signature matérielle **Android Keystore / iOS Secure Enclave** avant l'appel `/confirm`.
5. Renseigner `ANDROID_SHA256_FINGERPRINTS` et `APPLE_APP_ID` pour activer les App Links et Universal Links.
6. Brancher les rails de règlement réels (Mobile Money, cartes, wallet interne).
# bullpay
