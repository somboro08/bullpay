package com.bullpay

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage

/**
 * Affiche une bannière pour une demande de paiement. La notification ne porte
 * aucune autorisation : la toucher ouvre l'application, qui se déverrouille puis
 * relit la demande sur le serveur.
 *
 * Le jeton FCM est envoyé au serveur par l'application, avec la session de
 * l'utilisateur ; ce service n'appelle pas l'API.
 */
class PushMessagingService : FirebaseMessagingService() {

    override fun onMessageReceived(message: RemoteMessage) {
        val data = message.data
        if (data["type"] != "payment_request") return
        val paymentId = data["payment_id"] ?: return
        val merchant = data["merchant_name"] ?: "Marchand"

        ensureChannel(this)
        val open = Intent(Intent.ACTION_VIEW, Uri.parse("bullpay://pay/${Uri.encode(paymentId)}"))
            .setClass(this, SheetActivity::class.java)
        val pending = PendingIntent.getActivity(
            this, paymentId.hashCode(), open,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        // Sur l'écran verrouillé, ni marchand ni montant.
        val public = NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_iconsax_notification)
            .setContentTitle("BullPay")
            .setContentText("Une demande attend votre validation")
            .build()
        val notification = NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_iconsax_notification)
            .setColor(getColor(R.color.bp_primary))
            .setContentTitle("Paiement · $merchant")
            .setContentText("Touchez pour vérifier : ${data["description"] ?: "demande de paiement"}")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setPublicVersion(public)
            .setAutoCancel(true)
            .setContentIntent(pending)
            .build()
        (getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager)
            .notify(paymentId.hashCode(), notification)
    }

    companion object {
        const val CHANNEL_ID = "bullpay_payment_prompts"

        fun ensureChannel(context: Context) {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
            val manager = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (manager.getNotificationChannel(CHANNEL_ID) != null) return
            val channel = NotificationChannel(CHANNEL_ID, "Demandes de paiement", NotificationManager.IMPORTANCE_HIGH)
            channel.description = "Alertes pour valider un paiement"
            channel.enableVibration(true)
            manager.createNotificationChannel(channel)
        }
    }
}
