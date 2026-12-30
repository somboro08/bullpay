package com.bullpay

import android.os.Bundle
import com.facebook.react.ReactActivity
import com.facebook.react.ReactActivityDelegate
import com.facebook.react.defaults.DefaultNewArchitectureEntryPoint.fabricEnabled
import com.facebook.react.defaults.DefaultReactActivityDelegate

/**
 * Validation d'un paiement dans une feuille flottante, par-dessus l'application
 * où le lien a été touché. L'adresse reçue ne sert qu'à lire un identifiant :
 * la demande est toujours relue sur le serveur et validée par PIN ou empreinte.
 */
class SheetActivity : ReactActivity() {
    override fun getMainComponentName(): String = "BullpaySheet"

    override fun createReactActivityDelegate(): ReactActivityDelegate =
        object : DefaultReactActivityDelegate(this, "BullpaySheet", fabricEnabled) {
            override fun getLaunchOptions(): Bundle = Bundle().apply { putString("url", intent?.dataString) }
        }
}
