package com.bullpay

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.core.app.NotificationManagerCompat
import androidx.fragment.app.FragmentActivity
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.facebook.react.bridge.UiThreadUtil
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging

class BullpayBridgeModule(private val context: ReactApplicationContext) :
    ReactContextBaseJavaModule(context) {

    override fun getName(): String = "BullpayBridge"

    private val images = ImagePicker(context)

    override fun getConstants(): MutableMap<String, Any> = mutableMapOf("demo" to BuildConfig.DEMO)

    @ReactMethod
    fun closeSheet(promise: Promise) {
        (context.currentActivity as? SheetActivity)?.finish()
        promise.resolve(true)
    }

    @ReactMethod
    fun openApp(promise: Promise) {
        val open = Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        context.startActivity(open)
        (context.currentActivity as? SheetActivity)?.finish()
        promise.resolve(true)
    }

    @ReactMethod
    fun pickImage(promise: Promise) = UiThreadUtil.runOnUiThread { images.pick(promise) }

    @ReactMethod
    fun showDemoPayment(delaySeconds: Double, promise: Promise) {
        if (BuildConfig.DEMO) DemoPayment.schedule(context, delaySeconds.toInt())
        promise.resolve(BuildConfig.DEMO)
    }

    private inline fun <T> Promise.settle(code: String, block: () -> T) {
        try {
            resolve(block())
        } catch (e: Exception) {
            reject(code, e.message, e)
        }
    }

    @ReactMethod
    fun secureGet(key: String, promise: Promise) = promise.settle("STORE") { SecureStore.get(context, key) }

    @ReactMethod
    fun secureSet(key: String, value: String, promise: Promise) = promise.settle("STORE") {
        SecureStore.put(context, key, value)
        true
    }

    @ReactMethod
    fun secureRemove(key: String, promise: Promise) = promise.settle("STORE") {
        SecureStore.remove(context, key)
        true
    }

    @ReactMethod
    fun canUseBiometrics(promise: Promise) {
        val activity = context.currentActivity as? FragmentActivity
        promise.resolve(activity != null && BiometricAuthHelper.canAuthenticate(activity))
    }

    @ReactMethod
    fun getPublicKeyPem(promise: Promise) {
        // Sans empreinte enregistrée la clé ne peut pas être créée : le PIN suffit.
        promise.resolve(runCatching { BiometricAuthHelper.publicKeyPem() }.getOrDefault(""))
    }

    @ReactMethod
    fun signWithBiometrics(message: String, title: String, promise: Promise) {
        UiThreadUtil.runOnUiThread {
            val activity = context.currentActivity as? FragmentActivity
            if (activity == null) {
                promise.reject("BIOMETRIC", "Application en arrière-plan")
            } else {
                BiometricAuthHelper.sign(
                    activity, title, message,
                    onResult = { promise.resolve(it) },
                    onError = { promise.reject("BIOMETRIC", it) },
                )
            }
        }
    }

    /** Vide si Firebase n'est pas configuré : aucun faux jeton n'est fabriqué. */
    @ReactMethod
    fun getFcmToken(promise: Promise) {
        if (FirebaseApp.getApps(context).isEmpty()) {
            promise.resolve("")
            return
        }
        FirebaseMessaging.getInstance().token
            .addOnSuccessListener { promise.resolve(it ?: "") }
            .addOnFailureListener { promise.resolve("") }
    }

    @ReactMethod
    fun copyText(text: String, promise: Promise) = promise.settle("CLIPBOARD") {
        val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        clipboard.setPrimaryClip(ClipData.newPlainText("BullPay", text))
        true
    }

    @ReactMethod
    fun areNotificationsEnabled(promise: Promise) =
        promise.settle("NOTIFICATIONS") { NotificationManagerCompat.from(context).areNotificationsEnabled() }

    @ReactMethod
    fun openNotificationSettings(promise: Promise) = promise.settle("SETTINGS") {
        PushMessagingService.ensureChannel(context)
        val intent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
        } else {
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
                .setData(android.net.Uri.parse("package:${context.packageName}"))
        }
        context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        true
    }
}
