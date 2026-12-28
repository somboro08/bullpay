package com.bullpay

import android.app.Activity
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.os.Build
import android.provider.MediaStore
import android.util.Base64
import com.facebook.react.bridge.ActivityEventListener
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import java.io.ByteArrayOutputStream
import kotlin.math.max

/** Ouvre la galerie, réduit la photo à 1600 px et la renvoie en JPEG base64. */
class ImagePicker(private val context: ReactApplicationContext) : ActivityEventListener {
    private var pending: Promise? = null

    init {
        context.addActivityEventListener(this)
    }

    fun pick(promise: Promise) {
        val activity = context.currentActivity
        if (activity == null || pending != null) {
            promise.reject("IMAGE", "Galerie indisponible")
            return
        }
        pending = promise
        val intent = Intent(Intent.ACTION_GET_CONTENT).setType("image/*").addCategory(Intent.CATEGORY_OPENABLE)
        try {
            activity.startActivityForResult(intent, REQUEST)
        } catch (e: Exception) {
            pending = null
            promise.reject("IMAGE", "Aucune application de photos")
        }
    }

    override fun onActivityResult(activity: Activity, requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != REQUEST) return
        val promise = pending ?: return
        pending = null
        val uri = data?.data
        if (resultCode != Activity.RESULT_OK || uri == null) {
            promise.resolve("")
            return
        }
        Thread {
            try {
                val bitmap = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    // ImageDecoder applique l'orientation EXIF ; on réduit dès le décodage.
                    ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, uri)) { decoder, info, _ ->
                        val largest = max(info.size.width, info.size.height)
                        if (largest > MAX_SIDE) {
                            decoder.setTargetSize(info.size.width * MAX_SIDE / largest, info.size.height * MAX_SIDE / largest)
                        }
                        decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    }
                } else {
                    @Suppress("DEPRECATION")
                    val full = MediaStore.Images.Media.getBitmap(context.contentResolver, uri)
                    val largest = max(full.width, full.height)
                    if (largest > MAX_SIDE) {
                        Bitmap.createScaledBitmap(full, full.width * MAX_SIDE / largest, full.height * MAX_SIDE / largest, true)
                    } else {
                        full
                    }
                }
                val out = ByteArrayOutputStream()
                bitmap.compress(Bitmap.CompressFormat.JPEG, 80, out)
                promise.resolve(Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP))
            } catch (e: Exception) {
                promise.reject("IMAGE", "Photo illisible")
            }
        }.start()
    }

    override fun onNewIntent(intent: Intent) {}

    private companion object {
        const val REQUEST = 4101
        const val MAX_SIDE = 1600
    }
}
