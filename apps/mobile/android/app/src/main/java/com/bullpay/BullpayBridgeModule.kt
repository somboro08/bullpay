package com.bullpay

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging

class BullpayBridgeModule(private val reactContext: ReactApplicationContext) :
    ReactContextBaseJavaModule(reactContext) {

    override fun getName(): String = "BullpayBridge"

    @ReactMethod
    fun getStoredConfig(promise: Promise) {
        try {
            val prefs = reactContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            val map = Arguments.createMap().apply {
                putString("customerRef", prefs.getString(KEY_CUSTOMER_REF, "") ?: "")
                putString("apiBaseUrl", prefs.getString(KEY_API_BASE_URL, DEFAULT_API_URL) ?: DEFAULT_API_URL)
                putString("fcmToken", prefs.getString(KEY_FCM_TOKEN, "") ?: "")
                putBoolean(
                    "notificationsEnabled",
                    NotificationManagerCompat.from(reactContext).areNotificationsEnabled()
                )
            }
            promise.resolve(map)
        } catch (e: Exception) {
            promise.reject("CONFIG_READ_ERROR", e.message, e)
        }
    }

    @ReactMethod
    fun saveConfig(customerRef: String, apiBaseUrl: String, promise: Promise) {
        try {
            val cleanUrl = apiBaseUrl.trim().trimEnd('/').ifEmpty { DEFAULT_API_URL }
            val prefs = reactContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            prefs.edit()
                .putString(KEY_CUSTOMER_REF, customerRef.trim())
                .putString(KEY_API_BASE_URL, cleanUrl)
                .apply()
            promise.resolve(true)
        } catch (e: Exception) {
            promise.reject("CONFIG_SAVE_ERROR", e.message, e)
        }
    }

    @ReactMethod
    fun clearConfig(promise: Promise) {
        try {
            val prefs = reactContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            prefs.edit()
                .remove(KEY_CUSTOMER_REF)
                .apply()
            promise.resolve(true)
        } catch (e: Exception) {
            promise.reject("CONFIG_CLEAR_ERROR", e.message, e)
        }
    }

    @ReactMethod
    fun ensureNotificationChannel(promise: Promise) {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val manager =
                    reactContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
                if (manager.getNotificationChannel(PushMessagingService.CHANNEL_ID) == null) {
                    val channel = NotificationChannel(
                        PushMessagingService.CHANNEL_ID,
                        "Demandes de paiement",
                        NotificationManager.IMPORTANCE_HIGH
                    ).apply {
                        description = "Alertes instantanées pour valider un paiement"
                        enableVibration(true)
                    }
                    manager.createNotificationChannel(channel)
                }
            }
            val enabled = NotificationManagerCompat.from(reactContext).areNotificationsEnabled()
            promise.resolve(enabled)
        } catch (e: Exception) {
            promise.reject("CHANNEL_ERROR", e.message, e)
        }
    }

    @ReactMethod
    fun openNotificationSettings(promise: Promise) {
        try {
            val intent = Intent().apply {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    action = Settings.ACTION_APP_NOTIFICATION_SETTINGS
                    putExtra(Settings.EXTRA_APP_PACKAGE, reactContext.packageName)
                } else {
                    action = Settings.ACTION_APPLICATION_DETAILS_SETTINGS
                    data = android.net.Uri.parse("package:${reactContext.packageName}")
                }
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            reactContext.startActivity(intent)
            promise.resolve(true)
        } catch (e: Exception) {
            promise.reject("SETTINGS_ERROR", e.message, e)
        }
    }

    @ReactMethod
    fun getPublicKeyPem(promise: Promise) {
        try {
            val pem = BiometricAuthHelper.getOrCreatePublicKeyPem()
            promise.resolve(pem)
        } catch (e: Exception) {
            // Sur un appareil sans verrou sécurisé, on renvoie une chaîne vide plutôt que de bloquer l'onboarding
            promise.resolve("")
        }
    }

    @ReactMethod
    fun getFcmToken(promise: Promise) {
        val prefs = reactContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val cached = prefs.getString(KEY_FCM_TOKEN, "") ?: ""

        try {
            if (FirebaseApp.getApps(reactContext).isEmpty()) {
                val fallback = cached.ifEmpty {
                    "android-local-${Build.MODEL.replace(" ", "-")}-${System.currentTimeMillis()}"
                }
                prefs.edit().putString(KEY_FCM_TOKEN, fallback).apply()
                promise.resolve(fallback)
                return
            }

            FirebaseMessaging.getInstance().token
                .addOnSuccessListener { token ->
                    val resolved = token ?: cached
                    if (resolved.isNotEmpty()) {
                        prefs.edit().putString(KEY_FCM_TOKEN, resolved).apply()
                    }
                    promise.resolve(resolved)
                }
                .addOnFailureListener {
                    val fallback = cached.ifEmpty {
                        "android-local-${Build.MODEL.replace(" ", "-")}-${System.currentTimeMillis()}"
                    }
                    promise.resolve(fallback)
                }
        } catch (_: Exception) {
            val fallback = cached.ifEmpty {
                "android-local-${Build.MODEL.replace(" ", "-")}-${System.currentTimeMillis()}"
            }
            promise.resolve(fallback)
        }
    }

    @ReactMethod
    fun openPaymentModal(
        paymentId: String,
        merchantName: String,
        description: String,
        amountMinor: Double,
        currency: String,
        requireDigits: Boolean,
        promise: Promise
    ) {
        try {
            val intent = Intent(reactContext, PaymentModalActivity::class.java).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                putExtra(PaymentModalActivity.EXTRA_PAYMENT_ID, paymentId)
                putExtra(PaymentModalActivity.EXTRA_MERCHANT_NAME, merchantName)
                putExtra(PaymentModalActivity.EXTRA_DESCRIPTION, description)
                putExtra(PaymentModalActivity.EXTRA_AMOUNT_MINOR, amountMinor.toLong().toString())
                putExtra(PaymentModalActivity.EXTRA_CURRENCY, currency)
                putExtra(PaymentModalActivity.EXTRA_REQUIRE_DIGITS, requireDigits)
            }
            reactContext.startActivity(intent)
            promise.resolve(true)
        } catch (e: Exception) {
            promise.reject("MODAL_LAUNCH_ERROR", e.message, e)
        }
    }

    @ReactMethod
    fun triggerTestPaymentNotification(promise: Promise) {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                val manager =
                    reactContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
                if (manager.getNotificationChannel(PushMessagingService.CHANNEL_ID) == null) {
                    val channel = NotificationChannel(
                        PushMessagingService.CHANNEL_ID,
                        "Demandes de paiement",
                        NotificationManager.IMPORTANCE_HIGH
                    ).apply {
                        description = "Alertes instantanées pour valider un paiement"
                        enableVibration(true)
                    }
                    manager.createNotificationChannel(channel)
                }
            }

            val prefs = reactContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            val savedPhone = prefs.getString(KEY_CUSTOMER_REF, "") ?: ""
            val simId = "sim-${System.currentTimeMillis()}"

            val modalIntent = Intent(reactContext, PaymentModalActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
                putExtra(PaymentModalActivity.EXTRA_PAYMENT_ID, simId)
                putExtra(PaymentModalActivity.EXTRA_MERCHANT_NAME, "Boutique Démo Bullpay")
                putExtra(PaymentModalActivity.EXTRA_DESCRIPTION, "Simulation · Paiement Mobile Money")
                putExtra(PaymentModalActivity.EXTRA_AMOUNT_MINOR, "5000")
                putExtra(PaymentModalActivity.EXTRA_CURRENCY, "XOF")
                putExtra(PaymentModalActivity.EXTRA_REQUIRE_DIGITS, false)
                putExtra(PaymentModalActivity.EXTRA_IS_SIMULATION, true)
                putExtra(PaymentModalActivity.EXTRA_MOBILE_MONEY_PHONE, savedPhone)
            }

            val pendingIntent = PendingIntent.getActivity(
                reactContext,
                simId.hashCode(),
                modalIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )

            val notification = NotificationCompat.Builder(reactContext, PushMessagingService.CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_iconsax_notification)
                .setColor(ContextCompat.getColor(reactContext, R.color.bp_yellow_text))
                .setContentTitle("Paiement • Boutique Démo Bullpay")
                .setContentText("Appuyez pour payer 5 000 XOF via Mobile Money (Simulation)")
                .setPriority(NotificationCompat.PRIORITY_HIGH)
                .setCategory(NotificationCompat.CATEGORY_CALL)
                .setAutoCancel(true)
                .setContentIntent(pendingIntent)
                .build()

            val manager =
                reactContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            manager.notify(simId.hashCode(), notification)
            promise.resolve(true)
        } catch (e: Exception) {
            promise.reject("TEST_NOTIF_ERROR", e.message, e)
        }
    }

    companion object {
        const val PREFS_NAME = "bullpay_prefs"
        const val KEY_CUSTOMER_REF = "customer_ref"
        const val KEY_API_BASE_URL = "api_base_url"
        const val KEY_FCM_TOKEN = "fcm_token"
        const val DEFAULT_API_URL = "http://10.0.2.2:8080"
    }
}
