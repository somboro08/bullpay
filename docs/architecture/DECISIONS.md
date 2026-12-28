# Décisions d'architecture
| # | Décision | Alternative écartée | Raison |
|---|---|---|---|
| 1 | Monolithe modulaire | Microservices | Une seule équipe ; transactions simples |
| 2 | Stockage documentaire derrière `store.DB` | Schéma relationnel | Permet de tester sans base ; dette notée dans DATA_MODEL |
| 3 | Un même PIN pour déverrouiller et payer | Deux PIN | Moins d'oublis ; à confirmer |
| 4 | Validation dans l'application | Fenêtre native | Une seule implémentation, authentifiée |
| 5 | Navigation et animations maison | react-navigation | Aucune dépendance ajoutée ; à reconsidérer si les parcours grossissent |
| 6 | Facturation périodique = demandes à valider | Prélèvement automatique | Aucun débit sans accord |
