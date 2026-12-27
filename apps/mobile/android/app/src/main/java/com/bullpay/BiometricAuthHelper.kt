package com.bullpay

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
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
 * Clé ECDSA P-256 dans le matériel sécurisé, utilisable uniquement après une
 * biométrie forte. Sans signature, il n'y a pas de validation : le repli est le
 * PIN BullPay, vérifié par le serveur.
 */
object BiometricAuthHelper {
    private const val PROVIDER = "AndroidKeyStore"
    private const val ALIAS = "bullpay_payment_signing_key_v2"
    private const val STRONG = BiometricManager.Authenticators.BIOMETRIC_STRONG

    fun canAuthenticate(activity: FragmentActivity): Boolean =
        BiometricManager.from(activity).canAuthenticate(STRONG) == BiometricManager.BIOMETRIC_SUCCESS

    private fun keyStore() = KeyStore.getInstance(PROVIDER).apply { load(null) }

    fun publicKeyPem(): String {
        if (!keyStore().containsAlias(ALIAS)) generate()
        val encoded = Base64.encodeToString(keyStore().getCertificate(ALIAS).publicKey.encoded, Base64.NO_WRAP)
        return "-----BEGIN PUBLIC KEY-----\n${encoded.chunked(64).joinToString("\n")}\n-----END PUBLIC KEY-----"
    }

    private fun generate() {
        val generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, PROVIDER)
        generator.initialize(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_SIGN)
                .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                .setDigests(KeyProperties.DIGEST_SHA256)
                .setUserAuthenticationRequired(true)
                .build()
        )
        generator.generateKeyPair()
    }

    /** @param onResult signature en base64, ou chaîne vide si l'utilisateur annule. */
    fun sign(
        activity: FragmentActivity,
        title: String,
        message: String,
        onResult: (String) -> Unit,
        onError: (String) -> Unit,
    ) {
        val signature = try {
            Signature.getInstance("SHA256withECDSA").apply {
                initSign(keyStore().getKey(ALIAS, null) as PrivateKey)
            }
        } catch (_: KeyPermanentlyInvalidatedException) {
            keyStore().deleteEntry(ALIAS)
            onError("Vos empreintes ont changé. Utilisez votre PIN puis réactivez la biométrie.")
            return
        } catch (_: Exception) {
            onError("Biométrie indisponible. Utilisez votre PIN.")
            return
        }

        val callback = object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                try {
                    val authorized = requireNotNull(result.cryptoObject?.signature)
                    authorized.update(message.toByteArray(Charsets.UTF_8))
                    onResult(Base64.encodeToString(authorized.sign(), Base64.NO_WRAP))
                } catch (_: Exception) {
                    onError("Signature impossible. Utilisez votre PIN.")
                }
            }

            override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                val cancelled = errorCode == BiometricPrompt.ERROR_NEGATIVE_BUTTON ||
                    errorCode == BiometricPrompt.ERROR_USER_CANCELED ||
                    errorCode == BiometricPrompt.ERROR_CANCELED
                if (cancelled) onResult("") else onError(errString.toString())
            }
        }
        val info = BiometricPrompt.PromptInfo.Builder()
            .setTitle(title)
            .setNegativeButtonText("Utiliser mon PIN")
            .setAllowedAuthenticators(STRONG)
            .build()
        BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), callback)
            .authenticate(info, BiometricPrompt.CryptoObject(signature))
    }
}
