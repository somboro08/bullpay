# Sécurité
- OTP à 6 chiffres, 5 minutes, essais et envois limités.
- PIN haché (PBKDF2 + poivre `APP_SECRET`), verrouillage après 5 échecs.
- Biométrie : signature ECDSA d'une clé matérielle sur `id|chiffres|biometric`.
- Jetons chiffrés par l'Android Keystore ; hachés côté serveur ; réutilisation d'un ancien jeton = session révoquée.
- Production par défaut : le serveur refuse de démarrer sans secrets ; le mode développement doit être demandé (`APP_ENV=development`).
- Aucun PIN bancaire, code USSD ou numéro de carte n'est demandé ou stocké.

## Risques connus, non résolus
1. Les pages publiques (lien, catalogue) ne vérifient pas que le numéro saisi appartient au visiteur. Avec MoMo, un tiers peut provoquer une demande sur le téléphone d'un autre ou bloquer du stock quelques minutes. Plafonné à 3 demandes en attente par numéro. **À décider avant ouverture au public.**
2. Quelqu'un connaissant un numéro peut épuiser son quota de codes SMS d'une heure. Pas de plafond SMS global.
3. Les tâches de fond supposent une seule instance du serveur (notifications et webhooks pourraient partir en double à plusieurs).
4. Le premier stockage de l'application sur iOS n'est pas implémenté ; iOS n'est pas livrable.
5. Aucun audit externe ni certification.

## Mode staging, e-mail et photos

- `staging` est durci comme la production ; seul le simulateur de paiement s'ajoute.
- Connexion par e-mail : un compte existant ne reçoit un code qu'à l'adresse de sa
  création. Risque restant : le premier inscrit peut réserver le numéro d'un autre.
  Désactivée en production sauf `EMAIL_LOGIN=true`.
- Photos : réservées aux marchands, type lu dans le contenu, 2 Mo au plus. Elles
  sont publiques. Aucun quota de stockage par marchand.
