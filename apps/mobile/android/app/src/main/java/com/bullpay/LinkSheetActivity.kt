package com.bullpay

import android.annotation.SuppressLint
import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.view.View
import android.view.Window
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.LinearLayout

/** Page produit ou lien de paiement dans une feuille flottante. */
class LinkSheetActivity : Activity() {
    private lateinit var web: WebView

    /** Seul notre site est affiché ici : l'activité est ouverte à d'autres applications. */
    private fun ours(uri: Uri?) = uri != null && uri.scheme == "https" && uri.host == BuildConfig.WEB_HOST

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        requestWindowFeature(Window.FEATURE_NO_TITLE)
        val url = intent?.data
        if (!ours(url)) {
            finish()
            return
        }
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            setBackgroundColor(Color.WHITE)
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                    val target = request.url
                    if (ours(target)) return false
                    val open = Intent(Intent.ACTION_VIEW, target)
                    if (target.scheme == "bullpay") open.setClass(this@LinkSheetActivity, SheetActivity::class.java)
                    try {
                        startActivity(open)
                        if (target.scheme == "bullpay") finish()
                    } catch (_: ActivityNotFoundException) {
                        // Aucune application pour cette adresse : on reste sur la page.
                    }
                    return true
                }
            }
        }
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(Color.parseColor("#66000000"))
            fitsSystemWindows = true
        }
        // Toucher la zone assombrie ferme la feuille.
        root.addView(View(this).apply { setOnClickListener { finish() } }, LinearLayout.LayoutParams(-1, 0, 1f))
        root.addView(web, LinearLayout.LayoutParams(-1, 0, 7f))
        setContentView(root)
        web.loadUrl(url.toString())
    }

    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        if (::web.isInitialized && web.canGoBack()) web.goBack() else finish()
    }

    override fun onDestroy() {
        if (::web.isInitialized) web.destroy()
        super.onDestroy()
    }
}
