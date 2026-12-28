# Modèle de données
Une table PostgreSQL `documents` (collection, identifiant, propriétaire, JSON), créée au démarrage. Sans `DATABASE_URL`, mémoire (développement).

Entités : utilisateurs, sessions, appareils, OTP ; marchands ; paiements, écritures en partie double, clés d'idempotence ; liens ; catalogues, produits, commandes ; échéanciers ; file de notifications et de webhooks.

Montants : entiers en unité mineure (XOF sans décimales).

**Limites assumées** : les écritures sont sérialisées par un verrou global et les listes sont filtrées en mémoire. Simple et sûr pour un lancement pilote ; à remplacer par des tables relationnelles indexées avant un volume important. L'interface `store.DB` isole ce changement, mais il faudra aussi ajouter des requêtes indexées aux modules.
