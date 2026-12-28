# Vue d'ensemble
```
apps/api/internal
  platform/   briques techniques : stockage, événements, HTTP, configuration, montants, téléphone, limites
  modules/    identity, merchants, providers, payments, webhooks, notifications, links, catalog, orders, billing
  app/        seul endroit qui connaît tous les modules (câblage, middlewares, tâches)
```
Règles :
- un module expose un `Service` et des `Routes(mux)` ;
- il reçoit ce dont il a besoin des autres par des fonctions, câblées dans `app` ;
- les réactions passent par le bus `events`, dans la même transaction que le changement.

**Ajouter un moyen de paiement** : implémenter `providers.Provider` et l'enregistrer dans `app.New`.
**Ajouter un module** : créer `modules/x`, l'instancier et appeler `Routes` dans `app`, ajouter ses routes à `scripts/gen-openapi.py` (un test échoue sinon).

Mobile (`apps/mobile/src`) : `core` (API, session, natif), `ui`, `nav`, `screens`. Kotlin : stockage chiffré, biométrie, notifications.
