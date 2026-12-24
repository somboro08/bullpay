# Signature Android & Empreintes SHA-1 / SHA-256

> **Sécurité :** ce dépôt GitHub est **public**. Le fichier privé `apps/mobile/android/app/bullpay-debug.keystore` a été généré localement et est **exclu par `.gitignore`** (`*.keystore`, `*.jks`, `keystore.properties`). Ne committez jamais votre keystore de release.

## Empreintes du keystore debug généré

- **Alias :** `bullpay-debug`
- **SHA-1 (Firebase Console / Google Sign-In) :**
  `01:5E:90:39:2F:E1:34:A2:48:81:24:99:52:0E:7D:6A:44:50:5D:F4`
- **SHA-256 (Android App Links / `/.well-known/assetlinks.json`) :**
  `7E:27:83:00:23:D9:F8:30:C1:6D:21:15:39:5D:24:CD:1E:46:DC:04:C8:30:FF:3C:76:87:55:57:69:C3:D3:84`

## Où renseigner ces empreintes

1. **Firebase Console** → Paramètres du projet → Application Android `com.bullpay` → *Ajouter une empreinte* :
   collez le **SHA-1** et le **SHA-256**.
2. **Backend Bullpay** (`apps/api/.env`) :
   ```env
   ANDROID_SHA256_FINGERPRINTS=7E:27:83:00:23:D9:F8:30:C1:6D:21:15:39:5D:24:CD:1E:46:DC:04:C8:30:FF:3C:76:87:55:57:69:C3:D3:84
   ```
   L’endpoint `GET /.well-known/assetlinks.json` exposera automatiquement cette empreinte.

## Régénérer ou créer le keystore release

```bash
chmod +x apps/mobile/android/generate-keystore.sh
./apps/mobile/android/generate-keystore.sh debug    # dev local
./apps/mobile/android/generate-keystore.sh release  # production
```

Pour signer l’APK/AAB avec Gradle, copiez `keystore.properties.example` vers `keystore.properties` et configurez `signingConfigs` dans `app/build.gradle`.
