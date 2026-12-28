#!/usr/bin/env python3
"""Generates packages/openapi/openapi.yaml. Edit this file, not the YAML.

TestOpenAPIMatchesRoutes (apps/api) fails when the routes and this list differ.
"""
import pathlib

# method, path, tag, auth, summary, request fields
ROUTES = [
    ("GET", "/v1/auth/channels", "auth", "none", "Canaux de connexion disponibles", ""),
    ("POST", "/v1/auth/otp/request", "auth", "none", "Envoyer un code OTP (SMS, ou e-mail si fourni)", "phone email"),
    ("POST", "/v1/auth/otp/verify", "auth", "none", "Vérifier le code et ouvrir une session", "phone code"),
    ("POST", "/v1/auth/refresh", "auth", "none", "Renouveler les jetons (rotation)", "refresh_token"),
    ("POST", "/v1/auth/logout", "auth", "user", "Fermer la session", ""),
    ("GET", "/v1/me", "profile", "user", "Profil", ""),
    ("PUT", "/v1/me", "profile", "user", "Modifier le profil", "first_name last_name email"),
    ("DELETE", "/v1/me", "profile", "user", "Supprimer le compte", "pin"),
    ("PUT", "/v1/me/pin", "security", "user", "Créer ou changer le PIN", "pin"),
    ("POST", "/v1/me/pin/verify", "security", "user", "Vérifier le PIN (déverrouillage)", "pin"),
    ("POST", "/v1/me/devices", "security", "user", "Enregistrer l'appareil", "platform push_token public_key_pem pin"),
    ("GET", "/v1/me/sessions", "security", "user", "Sessions actives", ""),
    ("DELETE", "/v1/me/sessions/{id}", "security", "user", "Révoquer une session", ""),
    ("GET", "/v1/me/activity", "payer", "user", "Demandes et historique de l'utilisateur", ""),
    ("GET", "/v1/me/payments/{id}", "payer", "user", "Détail d'une demande reçue", ""),
    ("POST", "/v1/me/payments/{id}/confirm", "payer", "user", "Valider (PIN ou signature biométrique)", "digits pin signature"),
    ("POST", "/v1/me/payments/{id}/reject", "payer", "user", "Refuser", "reason"),
    ("POST", "/v1/payments/requests", "payments", "merchant", "Créer une demande (Idempotency-Key)",
     "amount_minor currency merchant_ref description customer_ref settlement_rail webhook_url require_digits_match expires_in_seconds"),
    ("GET", "/v1/payments/requests", "payments", "merchant", "Lister les demandes", ""),
    ("GET", "/v1/payments/requests/{id}", "payments", "none", "Vue publique d'une demande", ""),
    ("GET", "/v1/payments/requests/{id}/details", "payments", "merchant", "Détail et écritures", ""),
    ("POST", "/v1/payments/requests/{id}/cancel", "payments", "merchant", "Annuler une demande en attente", ""),
    ("POST", "/v1/payments/requests/{id}/simulate", "payments", "merchant", "Simuler (développement seulement)", "outcome"),
    ("GET", "/v1/payments/stats", "payments", "merchant", "Indicateurs", ""),
    ("GET", "/v1/ledger/entries", "payments", "merchant", "Écritures comptables", ""),
    ("GET", "/v1/providers", "providers", "none", "Moyens de paiement et capacités", ""),
    ("POST", "/v1/providers/callback/{id}", "providers", "none", "Rappel fournisseur (déclenche une vérification)", ""),
    ("PUT", "/v1/providers/callback/{id}", "providers", "none", "Rappel fournisseur (déclenche une vérification)", ""),
    ("GET", "/v1/merchants", "merchants", "merchant", "Espace marchand", ""),
    ("POST", "/v1/merchants", "merchants", "merchant", "Créer un espace marchand", "name default_webhook"),
    ("POST", "/v1/merchants/{id}/rotate-key", "merchants", "merchant", "Renouveler la clé API", ""),
    ("POST", "/v1/links", "links", "merchant", "Créer un lien", "title description amount_minor currency max_uses expires_at"),
    ("GET", "/v1/links", "links", "merchant", "Lister les liens", ""),
    ("POST", "/v1/links/{code}/disable", "links", "merchant", "Désactiver un lien", ""),
    ("GET", "/v1/public/links/{code}", "links", "none", "Lien public", ""),
    ("POST", "/v1/public/links/{code}/pay", "links", "none", "Payer via un lien", "phone rail"),
    ("POST", "/v1/catalogs", "catalogs", "merchant", "Créer un catalogue", "name description cover_url status"),
    ("GET", "/v1/catalogs", "catalogs", "merchant", "Lister les catalogues", ""),
    ("GET", "/v1/catalogs/{id}", "catalogs", "merchant", "Catalogue et produits", ""),
    ("PUT", "/v1/catalogs/{id}", "catalogs", "merchant", "Modifier un catalogue", "name description cover_url status"),
    ("POST", "/v1/catalogs/{id}/products", "catalogs", "merchant", "Ajouter un produit",
     "title description images price_minor currency sale_mode sku stock variants"),
    ("PUT", "/v1/catalogs/{id}/products/{product}", "catalogs", "merchant", "Modifier un produit",
     "title description images price_minor currency sale_mode sku stock variants active"),
    ("GET", "/v1/public/catalogs/{id}", "catalogs", "none", "Catalogue publié", ""),
    ("GET", "/v1/public/products/{id}", "catalogs", "none", "Fiche produit publiée", ""),
    ("POST", "/v1/media", "catalogs", "merchant", "Envoyer une photo", "data_base64"),
    ("GET", "/v1/media/{id}", "catalogs", "none", "Lire une photo (stockage en base)", ""),
    ("POST", "/v1/public/orders", "orders", "none", "Commander (total calculé par le serveur)", "catalog_id phone rail items"),
    ("GET", "/v1/public/orders/{id}", "orders", "none", "Suivre une commande", ""),
    ("GET", "/v1/orders", "orders", "merchant", "Commandes reçues", ""),
    ("POST", "/v1/schedules", "billing", "merchant", "Créer une facturation périodique",
     "customer_ref description amount_minor currency interval start_at end_at"),
    ("GET", "/v1/schedules", "billing", "merchant", "Lister les échéanciers", ""),
    ("POST", "/v1/schedules/{id}/stop", "billing", "merchant", "Arrêter un échéancier", ""),
    ("GET", "/v1/webhooks/deliveries", "webhooks", "merchant", "Journal des webhooks", ""),
    ("GET", "/healthz", "system", "none", "État du service", ""),
    ("GET", "/.well-known/assetlinks.json", "system", "none", "Liens Android vérifiés", ""),
    ("GET", "/.well-known/apple-app-site-association", "system", "none", "Liens universels iOS", ""),
]

TYPES = {"amount_minor": "integer", "price_minor": "integer", "stock": "integer", "max_uses": "integer",
         "expires_in_seconds": "integer", "require_digits_match": "boolean", "active": "boolean",
         "images": "array", "variants": "array", "items": "array"}


def main():
    out = ['openapi: 3.0.3', 'info:', '  title: BullPay API', '  version: "2.0.0"',
           '  description: >',
           '    Montants en unités mineures entières. Erreurs : {"error": message, "code": code}.',
           '    Statuts : PENDING, PROCESSING, UNKNOWN, APPROVED, REJECTED, CANCELLED, EXPIRED, FAILED.',
           'components:', '  securitySchemes:',
           '    merchantKey: {type: apiKey, in: header, name: X-API-Key}',
           '    userToken: {type: http, scheme: bearer}',
           'paths:']
    paths = {}
    for r in ROUTES:
        paths.setdefault(r[1], []).append(r)
    for path, routes in paths.items():
        out.append(f'  {path}:')
        for method, _, tag, auth, summary, fields in routes:
            out += [f'    {method.lower()}:', f'      tags: [{tag}]', f'      summary: "{summary}"']
            params = [p[1:-1] for p in path.split('/') if p.startswith('{')]
            if params:
                out.append('      parameters:')
                out += [f'        - {{name: {p}, in: path, required: true, schema: {{type: string}}}}' for p in params]
            if auth == "merchant":
                out.append('      security: [{merchantKey: []}, {userToken: []}]')
            elif auth == "user":
                out.append('      security: [{userToken: []}]')
            if fields:
                out += ['      requestBody:', '        content:', '          application/json:',
                        '            schema:', '              type: object', '              properties:']
                for f in fields.split():
                    t = TYPES.get(f, "string")
                    extra = ", items: {}" if t == "array" else ""
                    out.append(f'                {f}: {{type: {t}{extra}}}')
            out += ['      responses:', '        "2XX": {description: Succès}', '        "4XX": {description: Erreur}']
    target = pathlib.Path(__file__).resolve().parent.parent / "packages/openapi/openapi.yaml"
    target.write_text("\n".join(out) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
