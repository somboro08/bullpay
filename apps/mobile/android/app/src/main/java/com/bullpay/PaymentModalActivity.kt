package com.bullpay

import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.Editable
import android.text.TextWatcher
import android.view.KeyEvent
import android.view.View
import android.view.animation.DecelerateInterpolator
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import org.json.JSONObject
import java.io.OutputStreamWriter
import java.net.HttpURLConnection
import java.net.URL
import java.text.NumberFormat
import java.util.Locale
import java.util.concurrent.Executors

/**
 * Activity transparente isolée affichant le modal flottant Bullpay
 * par-dessus l'application en cours (Facebook, Instagram, LinkedIn, écran d'accueil…).
 *
 * Palette : gris-noir bleuté + gradient vertical imperceptible + accent jaune.
 * Après confirmation ou refus, un bref retour visuel s'anime puis finish()
 * rend immédiatement la main à l'écran précédent.
 */
class PaymentModalActivity : AppCompatActivity() {

    private val io = Executors.newSingleThreadExecutor()
    private val mainHandler = Handler(Looper.getMainLooper())
    private val apiBaseUrl: String
        get() = getSharedPreferences(BullpayBridgeModule.PREFS_NAME, MODE_PRIVATE)
            .getString(BullpayBridgeModule.KEY_API_BASE_URL, BullpayBridgeModule.DEFAULT_API_URL)
            ?.trimEnd('/') ?: BullpayBridgeModule.DEFAULT_API_URL

    private lateinit var paymentId: String
    private var requireDigits = false
    private var isSimulation = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_payment_modal)

        val deepLinkId = intent?.data?.lastPathSegment
        paymentId = intent.getStringExtra(EXTRA_PAYMENT_ID) ?: deepLinkId ?: run {
            finish()
            return
        }
        isSimulation = intent.getBooleanExtra(EXTRA_IS_SIMULATION, false) || paymentId.startsWith("sim-")

        val formContainer = findViewById<LinearLayout>(R.id.formContainer)
        val resultContainer = findViewById<LinearLayout>(R.id.resultContainer)
        val tvResultTitle = findViewById<TextView>(R.id.tvResultTitle)
        val tvResultSub = findViewById<TextView>(R.id.tvResultSub)

        val tvMerchant = findViewById<TextView>(R.id.tvMerchant)
        val tvAmount = findViewById<TextView>(R.id.tvAmount)
        val tvDescription = findViewById<TextView>(R.id.tvDescription)
        val digitsContainer = findViewById<LinearLayout>(R.id.digitsContainer)
        val etDigit1 = findViewById<EditText>(R.id.etDigit1)
        val etDigit2 = findViewById<EditText>(R.id.etDigit2)
        val mobileMoneyContainer = findViewById<LinearLayout>(R.id.mobileMoneyContainer)
        val etMobileMoney = findViewById<EditText>(R.id.etMobileMoney)
        val tvError = findViewById<TextView>(R.id.tvError)
        val btnReject = findViewById<Button>(R.id.btnReject)
        val btnApprove = findViewById<Button>(R.id.btnApprove)

        wireDigitBoxes(etDigit1, etDigit2, tvError)

        val merchant = intent.getStringExtra(EXTRA_MERCHANT_NAME) ?: "Chargement…"
        val amount = intent.getStringExtra(EXTRA_AMOUNT_MINOR)?.toLongOrNull()
        val currency = intent.getStringExtra(EXTRA_CURRENCY) ?: ""
        val description = intent.getStringExtra(EXTRA_DESCRIPTION) ?: ""
        requireDigits = intent.getBooleanExtra(EXTRA_REQUIRE_DIGITS, false)

        tvMerchant.text = merchant
        tvAmount.text = formatAmount(amount, currency)
        tvDescription.text = description
        if (requireDigits) {
            digitsContainer.visibility = View.VISIBLE
            etDigit1.requestFocus()
        }

        if (isSimulation) {
            mobileMoneyContainer.visibility = View.VISIBLE
            val savedPhone = getSharedPreferences(BullpayBridgeModule.PREFS_NAME, MODE_PRIVATE)
                .getString(BullpayBridgeModule.KEY_CUSTOMER_REF, "") ?: ""
            val initialPhone = intent.getStringExtra(EXTRA_MOBILE_MONEY_PHONE) ?: savedPhone
            if (initialPhone.isNotEmpty()) {
                etMobileMoney.setText(initialPhone)
            }
            etMobileMoney.requestFocus()
        } else if (intent.getStringExtra(EXTRA_MERCHANT_NAME) == null) {
            fetchPaymentDetails(tvMerchant, tvAmount, tvDescription, digitsContainer, etDigit1, tvError)
        }

        btnReject.setOnClickListener {
            setButtonsEnabled(btnReject, btnApprove, false)
            if (isSimulation) {
                showResultAndClose(false, formContainer, resultContainer, tvResultTitle, tvResultSub)
                return@setOnClickListener
            }
            submitDecision(
                approve = false,
                digits = "",
                formContainer = formContainer,
                resultContainer = resultContainer,
                tvResultTitle = tvResultTitle,
                tvResultSub = tvResultSub,
                tvError = tvError
            ) { setButtonsEnabled(btnReject, btnApprove, true) }
        }

        btnApprove.setOnClickListener {
            val mobileMoney = etMobileMoney.text.toString().replace("\\s+".toRegex(), "").trim()
            if (isSimulation && mobileMoney.length < 8) {
                showError(tvError, "Saisissez un numéro Mobile Money valide pour la simulation.")
                shakeView(mobileMoneyContainer)
                return@setOnClickListener
            }

            val digits = "${etDigit1.text}${etDigit2.text}".trim()
            if (requireDigits && digits.length != 2) {
                showError(tvError, "Saisissez les 2 chiffres affichés chez le marchand.")
                shakeView(digitsContainer)
                return@setOnClickListener
            }

            val payloadToSign = "$paymentId|$digits|biometric"
            BiometricAuthHelper.authenticateAndSign(
                activity = this,
                title = "Confirmer le paiement",
                subtitle = "${tvMerchant.text} · ${tvAmount.text}",
                payloadToSign = payloadToSign,
                onSuccess = { signatureBase64, method ->
                    setButtonsEnabled(btnReject, btnApprove, false)
                    if (isSimulation) {
                        showResultAndClose(
                            approved = true,
                            formContainer = formContainer,
                            resultContainer = resultContainer,
                            tvResultTitle = tvResultTitle,
                            tvResultSub = tvResultSub,
                            customSub = "Simulation · Mobile Money $mobileMoney"
                        )
                        return@authenticateAndSign
                    }
                    submitDecision(
                        approve = true,
                        digits = digits,
                        authMethod = method,
                        pinProof = signatureBase64,
                        formContainer = formContainer,
                        resultContainer = resultContainer,
                        tvResultTitle = tvResultTitle,
                        tvResultSub = tvResultSub,
                        tvError = tvError
                    ) { setButtonsEnabled(btnReject, btnApprove, true) }
                },
                onFallbackPin = {
                    setButtonsEnabled(btnReject, btnApprove, false)
                    if (isSimulation) {
                        showResultAndClose(
                            approved = true,
                            formContainer = formContainer,
                            resultContainer = resultContainer,
                            tvResultTitle = tvResultTitle,
                            tvResultSub = tvResultSub,
                            customSub = "Simulation · Mobile Money $mobileMoney"
                        )
                        return@authenticateAndSign
                    }
                    submitDecision(
                        approve = true,
                        digits = digits,
                        authMethod = "pin",
                        pinProof = "",
                        formContainer = formContainer,
                        resultContainer = resultContainer,
                        tvResultTitle = tvResultTitle,
                        tvResultSub = tvResultSub,
                        tvError = tvError
                    ) { setButtonsEnabled(btnReject, btnApprove, true) }
                },
                onError = { msg -> showError(tvError, msg) }
            )
        }
    }

    private fun wireDigitBoxes(et1: EditText, et2: EditText, tvError: TextView) {
        et1.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
            override fun afterTextChanged(s: Editable?) {
                tvError.visibility = View.GONE
                if (s?.length == 1) et2.requestFocus()
            }
        })
        et2.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
            override fun afterTextChanged(s: Editable?) {
                tvError.visibility = View.GONE
            }
        })
        et2.setOnKeyListener { _, keyCode, event ->
            if (keyCode == KeyEvent.KEYCODE_DEL && event.action == KeyEvent.ACTION_DOWN && et2.text.isEmpty()) {
                et1.requestFocus()
                true
            } else {
                false
            }
        }
    }

    private fun fetchPaymentDetails(
        tvMerchant: TextView,
        tvAmount: TextView,
        tvDescription: TextView,
        digitsContainer: LinearLayout,
        etDigit1: EditText,
        tvError: TextView
    ) {
        io.execute {
            try {
                val conn = (URL("$apiBaseUrl/v1/payments/requests/$paymentId").openConnection() as HttpURLConnection).apply {
                    requestMethod = "GET"
                    connectTimeout = 5000
                    readTimeout = 5000
                }
                val body = conn.inputStream.bufferedReader().use { it.readText() }
                val json = JSONObject(body)
                runOnUiThread {
                    tvMerchant.text = json.getString("merchant_name")
                    tvAmount.text = formatAmount(json.getLong("amount_minor"), json.getString("currency"))
                    tvDescription.text = json.getString("description")
                    requireDigits = json.optBoolean("require_digits_match", false)
                    if (requireDigits) {
                        digitsContainer.visibility = View.VISIBLE
                        etDigit1.requestFocus()
                    }
                }
            } catch (e: Exception) {
                runOnUiThread {
                    showError(tvError, "Impossible de charger la demande de paiement.")
                }
            }
        }
    }

    private fun submitDecision(
        approve: Boolean,
        digits: String,
        authMethod: String = "pin",
        pinProof: String = "",
        formContainer: LinearLayout,
        resultContainer: LinearLayout,
        tvResultTitle: TextView,
        tvResultSub: TextView,
        tvError: TextView,
        onErrorReset: () -> Unit
    ) {
        val path = if (approve) "confirm" else "reject"
        io.execute {
            try {
                val conn = (URL("$apiBaseUrl/v1/payments/requests/$paymentId/$path").openConnection() as HttpURLConnection).apply {
                    requestMethod = "POST"
                    doOutput = true
                    setRequestProperty("Content-Type", "application/json")
                    connectTimeout = 5000
                    readTimeout = 5000
                }
                val payload = JSONObject().apply {
                    if (approve) {
                        put("digits", digits)
                        put("auth_method", authMethod)
                        if (pinProof.isNotEmpty()) {
                            put("pin_proof", pinProof)
                        }
                    } else {
                        put("reason", "user_cancelled")
                    }
                }
                OutputStreamWriter(conn.outputStream).use { it.write(payload.toString()) }
                val code = conn.responseCode
                runOnUiThread {
                    if (code in 200..299) {
                        showResultAndClose(approve, formContainer, resultContainer, tvResultTitle, tvResultSub)
                    } else {
                        showError(tvError, "Validation impossible (code $code). Vérifiez le code ou l’expiration.")
                        onErrorReset()
                    }
                }
            } catch (e: Exception) {
                runOnUiThread {
                    showError(tvError, "Erreur réseau : ${e.message}")
                    onErrorReset()
                }
            }
        }
    }

    private fun showResultAndClose(
        approved: Boolean,
        formContainer: LinearLayout,
        resultContainer: LinearLayout,
        tvResultTitle: TextView,
        tvResultSub: TextView,
        customSub: String? = null
    ) {
        formContainer.visibility = View.GONE
        tvResultTitle.text = if (approved) "Paiement confirmé" else "Paiement refusé"
        tvResultTitle.setTextColor(getColor(if (approved) R.color.bp_success else R.color.bp_danger))
        tvResultSub.text = customSub ?: if (approved) "Retour à votre application…" else "Aucun montant débité."

        resultContainer.alpha = 0f
        resultContainer.translationY = 12f
        resultContainer.visibility = View.VISIBLE
        resultContainer.animate()
            .alpha(1f)
            .translationY(0f)
            .setDuration(220)
            .setInterpolator(DecelerateInterpolator())
            .start()

        mainHandler.postDelayed({ finish() }, 950)
    }

    private fun shakeView(view: View) {
        view.animate()
            .translationX(-12f)
            .setDuration(55)
            .withEndAction {
                view.animate().translationX(12f).setDuration(55).withEndAction {
                    view.animate().translationX(0f).setDuration(55).start()
                }.start()
            }.start()
    }

    private fun setButtonsEnabled(reject: Button, approve: Button, enabled: Boolean) {
        reject.isEnabled = enabled
        approve.isEnabled = enabled
        approve.alpha = if (enabled) 1f else 0.65f
    }

    private fun showError(tvError: TextView, message: String) {
        tvError.text = message
        tvError.visibility = View.VISIBLE
    }

    private fun formatAmount(amountMinor: Long?, currency: String): String {
        if (amountMinor == null) return "—"
        val formatted = NumberFormat.getIntegerInstance(Locale.FRANCE).format(amountMinor)
        return if (currency.isNotEmpty()) "$formatted $currency" else formatted
    }

    override fun onDestroy() {
        super.onDestroy()
        mainHandler.removeCallbacksAndMessages(null)
        io.shutdownNow()
    }

    companion object {
        const val EXTRA_PAYMENT_ID = "payment_id"
        const val EXTRA_MERCHANT_NAME = "merchant_name"
        const val EXTRA_DESCRIPTION = "description"
        const val EXTRA_AMOUNT_MINOR = "amount_minor"
        const val EXTRA_CURRENCY = "currency"
        const val EXTRA_REQUIRE_DIGITS = "require_digits_match"
        const val EXTRA_IS_SIMULATION = "is_simulation"
        const val EXTRA_MOBILE_MONEY_PHONE = "mobile_money_phone"
    }
}
