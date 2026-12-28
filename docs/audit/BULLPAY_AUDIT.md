# Audit du dépôt BullPay (commit 105f485)

## Résumé
La base démontrait le parcours notification → validation, mais n'était pas utilisable avec de l'argent réel : on pouvait valider un paiement sans s'authentifier. La refonte `refonte/modulaire` part de cet audit. L'implémentation a été demandée directement, sans étape de validation intermédiaire (prompts 01 et 02) : les choix à confirmer sont dans `docs/product/DECISIONS_A_CONFIRMER.md`.

## Architecture trouvée
API Go monolithique (`httpapi`, `payments`, `push`, `webhooks`, `settlement`), Next.js 15, React Native 0.78 avec modules Kotlin, extension Swift isolée, SDK TypeScript.

## Constats (avant refonte)
| Gravité | Constat | Traitement |
|---|---|---|
| Critique | `confirm` / `reject` sans authentification | Supprimés ; validation par l'utilisateur destinataire, PIN ou signature |
| Critique | Historique de tout numéro lisible anonymement | Supprimé |
| Critique | Enregistrement d'appareil anonyme (détournement de clé) | Authentifié, PIN exigé pour une clé |
| Critique | Règlement exécuté avant l'approbation atomique (double débit) | `PROCESSING` posé avant l'appel fournisseur |
| Critique | Repli « PIN » mobile approuvant sans preuve | Fenêtre native supprimée |
| Élevée | MTN : 202 traité comme payé, référence non UUID, jeton statique | Adaptateur réécrit, jamais vérifié contre MTN |
| Élevée | Wave : appel à `/v1/payout`, qui **envoie** de l'argent | Retiré |
| Élevée | Simulation silencieuse des rails non configurés | Bac à sable hors production uniquement |
| Élevée | Clé d'administration et clés de démo par défaut, CORS `*` | Plus de clé admin par défaut, CORS restreint en production |
| Moyenne | Secrets de webhook en clair, URL de webhook sans contrôle | Chiffrés (AES-GCM), URL contrôlées |
| Moyenne | Aucune authentification utilisateur (ni OTP ni PIN) | Ajoutée |

## Inventaire des besoins du pack
| Besoin | État | Écart restant |
|---|---|---|
| 03 Authentification OTP, profil, PIN, biométrie | Fait | OTP e-mail non fait ; envoi SMS à brancher |
| 04 Noyau de paiement | Fait | Règlement réel non vérifié |
| 05 Réception et validation | Fait | Non essayé sur un téléphone |
| 06 Fournisseurs | Partiel | Seul MTN MoMo (bac à sable à tester) ; pas de moyen de paiement lié par utilisateur |
| 07 Liens et facturation périodique | Fait (API) | Facturation périodique sans écran |
| 08 Catalogues et commandes | Partiel | Pas d'envoi d'images ; variantes et images non éditables depuis le mobile |
| 09 Navigation | Fait | — |
| 10 Historique et réglages | Partiel | Filtres statut, période, texte ; pas montant/devise/type ; pas de choix de langue ; conditions et confidentialité à rédiger |
| 11 Tests et exploitation | Partiel | Pas de métriques, drapeaux de fonctionnalités, ni tests de bout en bout sur appareil |

## Migration
Le nouveau stockage (table `documents`) ne reprend **pas** les données des anciennes tables. Aucune donnée de production n'est supposée exister ; sinon une migration est à écrire avant déploiement.
