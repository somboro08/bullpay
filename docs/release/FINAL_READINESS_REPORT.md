# Rapport de préparation

## Verdict : **pas prêt pour la production**

## Vérifié (localement, sans dépendances tierces)
- `go vet` et `go test -race -tags nodeps ./...` : réussis (parcours HTTP, concurrence, idempotence, PIN, OTP, signature, liens, stock, webhooks, contrat MoMo simulé, concordance OpenAPI).
- Compilation TypeScript du SDK.
- Aperçu des écrans mobiles et web dans un navigateur avec des substituts de React Native, Next.js et des icônes : ce n'est **pas** un test de l'application.
- Relecture indépendante du code de paiement : 12 défauts signalés ; corrigés sauf les limites listées dans SECURITY_MODEL (abus des pages publiques, quota OTP).

## Vérifié par la CI GitHub (branche `refonte/modulaire`)
API avec pgx et Redis compilés, tests dont PostgreSQL, démarrage du serveur et image Docker ; SDK et `next build` ; types et bundle mobile ; compilation Android/Kotlin ; contrat OpenAPI.

## Non vérifié
Tout essai sur un téléphone, avec Redis en fonctionnement, Firebase, des SMS ou un vrai fournisseur.

## Bloquants
1. Aucun fournisseur de paiement vérifié de bout en bout.
2. Aucune passerelle SMS.
3. Aucun essai sur appareil.
4. Vérification du numéro sur les pages publiques.
5. Domaine, `BULLPAY_API_URL`, keystore de publication, Firebase.
6. Conditions d'utilisation, confidentialité, cadre réglementaire.

## Déployer (préproduction)
1. Renseigner les variables de `apps/api/.env.example` (`APP_SECRET`, `DATABASE_URL`, `SMS_WEBHOOK_URL` obligatoires ; `APP_SECRET` ne doit plus changer ensuite).
2. Construire `apps/api/Dockerfile` et `apps/web/Dockerfile` ; une seule instance de l'API.
3. Surveiller `GET /healthz` et les journaux JSON. Sauvegarder PostgreSQL chaque jour et tester la restauration.
4. Retour arrière : redéployer l'image précédente (le schéma ne change pas).
