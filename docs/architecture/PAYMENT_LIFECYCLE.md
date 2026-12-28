# Cycle de vie d'un paiement
```
PENDING ──> PROCESSING ──> APPROVED | FAILED
   │            └──> UNKNOWN ──> APPROVED | FAILED
   └──> REJECTED | CANCELLED | EXPIRED | FAILED
```
- `PENDING` : attend le destinataire ; expire ; fermer la feuille ne change rien.
- `PROCESSING` est enregistré **avant** l'appel au fournisseur : une seule demande de débit.
- `UNKNOWN` : réponse perdue. Jamais traité comme un échec ; réconcilié en arrière-plan et sur rappel fournisseur (le contenu du rappel n'est pas cru, le statut est relu).
- Demande inconnue du fournisseur 10 minutes après l'envoi : `FAILED` (`not_received`).
- Trois mauvais codes à 2 chiffres : `FAILED`.
