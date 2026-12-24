package com.bullpay

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec

/**
 * Assistant biométrique & Android Keystore pour Bullpay :
 *  - Génère une paire de clés ECDSA P-256 stockée dans le matériel sécurisé (TEE / StrongBox si dispo)
 *  - Authentifie l'utilisateur via BiometricPrompt (empreinte / visage / verrou appareil)
 *  - Signe la charge utile "<paymentId>|<digits>|<authMethod>" pour fournir `pin_proof` au backend
 */
object BiometricAuthHelper {

    private const val KEYSTORE_PROVIDER = "AndroidKeyStore"
    private const val KEY_ALIAS = "bullpay_payment_signing_key"

    fun canAuthenticate(activity: FragmentActivity): Boolean {
        val manager = BiometricManager.from(activity)
        val authenticators = BiometricManager.Authenticators.BIOMETRIC_STRONG or
            BiometricManager.Authenticators.DEVICE_CREDENTIAL
        return manager.canAuthenticate(authenticators) == BiometricManager.BIOMETRIC_SUCCESS
    }

    /**
     * Retourne la clé publique au format PEM (SPKI) à envoyer à POST /v1/devices/register
     * afin que le backend vérifie la signature cryptographique sur /confirm.
     */
    fun getOrCreatePublicKeyPem(): String {
        val keyStore = KeyStore.getInstance(KEYSTORE_PROVIDER).apply { load(null) }
        if (!keyStore.containsAlias(KEY_ALIAS)) {
            generateSigningKeyPair()
        }
        val cert = keyStore.getCertificate(KEY_ALIAS)
        val encoded = Base64.encodeToString(cert.publicKey.encoded, Base64.NO_WRAP)
        val lines = encoded.chunked(64).joinToString("\n")
        return "-----BEGIN PUBLIC KEY-----\n$lines\n-----END PUBLIC KEY-----"
    }

    fun authenticateAndSign(
        activity: FragmentActivity,
        title: String,
        subtitle: String,
        payloadToSign: String,
        onSuccess: (signatureBase64: String, authMethod: String) -> Unit,
        onFallbackPin: () -> Unit,
        onError: (String) -> Unit
    ) {
        if (!canAuthenticate(activity)) {
            onFallbackPin()
            return
        }

        val executor = ContextCompat.getMainExecutor(activity)
        val prompt = BiometricPrompt(
            activity,
            executor,
            object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    try {
                        val sig = result.cryptoObject?.signature ?: createSignature()
                        sig.update(payloadToSign.toByteArray(Charsets.UTF_8))
                        val signed = Base64.encodeToString(sig.sign(), Base64.NO_WRAP)
                        onSuccess(signed, "biometric")
                    } catch (e: Exception) {
                        onError("Erreur de signature matérielle : ${e.message}")
                    }
                }

                override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                    if (errorCode == BiometricPrompt.ERROR_NEGATIVE_BUTTON) {
                        onFallbackPin()
                    } else if (errorCode != BiometricPrompt.ERROR_USER_CANCELED &&
                        errorCode != BiometricPrompt.ERROR_CANCELED
                    ) {
                        onError(errString.toString())
                    }
                }

                override fun onAuthenticationFailed() {
                    // L'OS laisse l'utilisateur réessayer ; ne pas fermer le modal.
                }
            }
        )

        val promptInfo = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title)
            .setSubtitle(subtitle)
            .setAllowedAuthenticators(
                BiometricManager.Authenticators.BIOMETRIC_STRONG or
                    BiometricManager.Authenticators.DEVICE_CREDENTIAL
            )
            .build()

        try {
            val sig = createSignature()
            prompt.authenticate(promptInfo, BiometricPrompt.CryptoObject(sig))
        } catch (_: Exception) {
            // Si la clé a été invalidée (nouvelle empreinte ajoutée), on retombe sur une auth simple.
            prompt.authenticate(promptInfo)
        }
    }

    private fun generateSigningKeyPair() {
        val kpg = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, KEYSTORE_PROVIDER)
        val spec = KeyGenParameterSpec.Builder(
            KEY_ALIAS,
            KeyProperties.PURPOSE_SIGN or KeyProperties.PURPOSE_VERIFY
        )
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256)
            .setUserAuthenticationRequired(true)
            .build()
        kpg.initialize(spec)
        kpg.generateKeyPair()
    }

    private fun createSignature(): Signature {
        val keyStore = KeyStore.getInstance(KEYSTORE_PROVIDER).apply { load(null) }
        if (!keyStore.containsAlias(KEY_ALIAS)) {
            generateSigningKeyPair()
        }
        val privateKey = keyStore.getKey(KEY_ALIAS, null) as PrivateKey
        return Signature.getInstance("SHA256withECDSA").apply {
            initSign(privateKey)
        }
    }
}
