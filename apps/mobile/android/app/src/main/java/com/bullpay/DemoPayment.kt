package com.bullpay

import android.app.Activity
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.Window
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat

/** Démonstration (builds de test) : aucune donnée envoyée, aucun argent débité. */
object DemoPayment {
    private const val NOTIFICATION_ID = 4102

    fun schedule(context: Context, delaySeconds: Int) {
        val app = context.applicationContext
        Handler(Looper.getMainLooper()).postDelayed({ notify(app) }, delaySeconds.coerceIn(0, 60) * 1000L)
    }

    private fun notify(context: Context) {
        PushMessagingService.ensureChannel(context)
        val open = PendingIntent.getActivity(
            context, NOTIFICATION_ID,
            Intent(context, DemoPaymentActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val notification = NotificationCompat.Builder(context, PushMessagingService.CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_iconsax_notification)
            .setColor(context.getColor(R.color.bp_primary))
            .setContentTitle("DÉMO · Boutique Soleil")
            .setContentText("Sac en pagne · 5 000 XOF. Appuyez pour payer.")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setContentIntent(open)
            .setAutoCancel(true)
            .build()
        val manager = NotificationManagerCompat.from(context)
        if (manager.areNotificationsEnabled()) {
            try {
                manager.notify(NOTIFICATION_ID, notification)
            } catch (_: SecurityException) {
                // Permission retirée entre-temps : la démo ne s'affiche pas.
            }
        }
    }
}

/** Fenêtre flottante au-dessus de l'application en cours. */
class DemoPaymentActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        requestWindowFeature(Window.FEATURE_NO_TITLE)
        val dp = resources.displayMetrics.density
        val box = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            setBackgroundColor(Color.WHITE)
            setPadding((24 * dp).toInt(), (24 * dp).toInt(), (24 * dp).toInt(), (24 * dp).toInt())
        }
        fun text(value: String, size: Float, color: Int, bold: Boolean = false) = TextView(this).apply {
            text = value
            textSize = size
            gravity = Gravity.CENTER
            setTextColor(color)
            if (bold) setTypeface(typeface, Typeface.BOLD)
            setPadding(0, (6 * dp).toInt(), 0, (6 * dp).toInt())
            box.addView(this)
        }
        val dark = Color.parseColor("#111B21")
        val primary = getColor(R.color.bp_primary)
        text("DÉMONSTRATION · aucun argent débité", 14f, Color.parseColor("#8A5300"), true)
        text("Boutique Soleil", 22f, dark, true)
        text("5 000 XOF", 40f, dark, true)
        text("Sac en pagne, fait main. Livraison à Cotonou.", 17f, dark)
        val result = text("", 18f, primary, true)
        val pay = Button(this).apply {
            text = "Payer"
            textSize = 20f
            isAllCaps = false
            setTextColor(Color.WHITE)
            setBackgroundColor(primary)
            minHeight = (60 * dp).toInt()
        }
        box.addView(pay, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
        pay.setOnClickListener {
            pay.isEnabled = false
            result.text = "Paiement simulé. Retour à votre application…"
            Handler(Looper.getMainLooper()).postDelayed({ finish() }, 1500)
        }
        setContentView(box)
        window.setLayout((resources.displayMetrics.widthPixels * 0.92).toInt(), LinearLayout.LayoutParams.WRAP_CONTENT)
    }
}
