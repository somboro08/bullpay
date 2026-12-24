package com.bullpay

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationCompat
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage

/**
 * Reçoit les "data messages" FCM haute priorité et affiche une bannière heads-up
 * par-dessus n'importe quelle application (Facebook, Instagram, LinkedIn, TikTok…).
 */
class PushMessagingService : FirebaseMessagingService() {

    override fun onMessageReceived(message: RemoteMessage) {
        val data = message.data
        if (data["type"] != "payment_request") return

        val paymentId = data["payment_id"] ?: return
        val merchantName = data["merchant_name"] ?: "Marchand vérifié"
        val description = data["description"] ?: "Paiement instantané"
        val amountMinor = data["amount_minor"] ?: "0"
        val currency = data["currency"] ?: "XOF"
        val requireDigits = data["require_digits_match"] == "true"

        ensureHighPriorityChannel()

        val modalIntent = Intent(this, PaymentModalActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
            putExtra(PaymentModalActivity.EXTRA_PAYMENT_ID, paymentId)
            putExtra(PaymentModalActivity.EXTRA_MERCHANT_NAME, merchantName)
            putExtra(PaymentModalActivity.EXTRA_DESCRIPTION, description)
            putExtra(PaymentModalActivity.EXTRA_AMOUNT_MINOR, amountMinor)
            putExtra(PaymentModalActivity.EXTRA_CURRENCY, currency)
            putExtra(PaymentModalActivity.EXTRA_REQUIRE_DIGITS, requireDigits)
        }

        val pendingIntent = PendingIntent.getActivity(
            this,
            paymentId.hashCode(),
            modalIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )

        val notification = NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_iconsax_notification)
            .setColor(getColor(R.color.bp_yellow))
            .setContentTitle("Paiement • $merchantName")
            .setContentText("Confirmer $amountMinor $currency — $description")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setAutoCancel(true)
            .setContentIntent(pendingIntent)
            .build()

        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        manager.notify(paymentId.hashCode(), notification)
    }

    override fun onNewToken(token: String) {
        super.onNewToken(token)
        val prefs = getSharedPreferences("bullpay_prefs", Context.MODE_PRIVATE)
        prefs.edit().putString("fcm_token", token).apply()
        val customerRef = prefs.getString("customer_ref", null) ?: return

        val apiBaseUrl = prefs.getString(
            BullpayBridgeModule.KEY_API_BASE_URL,
            BullpayBridgeModule.DEFAULT_API_URL
        )?.trimEnd('/') ?: BullpayBridgeModule.DEFAULT_API_URL

        Thread {
            try {
                val url = java.net.URL("$apiBaseUrl/v1/devices/register")
                val conn = (url.openConnection() as java.net.HttpURLConnection).apply {
                    requestMethod = "POST"
                    doOutput = true
                    setRequestProperty("Content-Type", "application/json")
                    connectTimeout = 5000
                    readTimeout = 5000
                }
                val payload = org.json.JSONObject().apply {
                    put("customer_ref", customerRef)
                    put("platform", "android")
                    put("push_token", token)
                    try {
                        put("public_key_pem", BiometricAuthHelper.getOrCreatePublicKeyPem())
                    } catch (_: Exception) {
                        // Clé matérielle optionnelle si l'appareil n'a pas de verrou sécurisé
                    }
                }
                java.io.OutputStreamWriter(conn.outputStream).use { it.write(payload.toString()) }
                conn.responseCode
            } catch (_: Exception) {
                // Retry lors de la prochaine ouverture de l'application
            }
        }.start()
    }

    private fun ensureHighPriorityChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (manager.getNotificationChannel(CHANNEL_ID) == null) {
                val channel = NotificationChannel(
                    CHANNEL_ID,
                    "Demandes de paiement",
                    NotificationManager.IMPORTANCE_HIGH
                ).apply {
                    description = "Alertes instantanées pour valider un paiement"
                    enableVibration(true)
                }
                manager.createNotificationChannel(channel)
            }
        }
    }

    companion object {
        const val CHANNEL_ID = "bullpay_payment_prompts"
    }
}
