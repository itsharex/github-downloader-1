package dev.mygo

import android.app.*
import android.content.*
import android.content.pm.PackageManager
import android.net.Uri
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import android.util.Base64
import java.io.File
import java.security.KeyStore
import java.security.MessageDigest
import java.util.concurrent.Executors
import javax.crypto.*
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject

internal object MobileData {
    private const val channel = "updates"
    private const val keyAlias = "GitTrove.account"
    private val io = Executors.newSingleThreadExecutor()
    @Volatile private var pending: String? = null

    fun open(intent: Intent) {
        val key = intent.data?.lastPathSegment ?: return
        pending = key
        PluginHost.emit("gittrove", "updates", null)
    }

    // The keystore key is non-exportable. A missing key never causes an
    // existing credential to be read as plaintext or silently replaced.
    private fun vault(c: Context, args: JSONObject): String {
        val ref = args.getString("Key").toByteArray()
        val file = AtomicFile(File(c.noBackupFilesDir, "account-" + digest(ref)))
        val op = args.getString("Op")
        if (op == "remove") { file.delete(); return "" }
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val key = store.getKey(keyAlias, null) as? SecretKey ?: run {
            check(op == "save")
            KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
                init(KeyGenParameterSpec.Builder(keyAlias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setKeySize(256).build())
                generateKey()
            }
        }
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        if (op == "load") {
            val data = file.readFully()
            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, data, 0, 12))
            cipher.updateAAD(ref)
            return Base64.encodeToString(cipher.doFinal(data, 12, data.size - 12), Base64.NO_WRAP)
        }
        check(op == "save")
        cipher.init(Cipher.ENCRYPT_MODE, key)
        cipher.updateAAD(ref)
        check(cipher.iv.size == 12)
        val sealed = cipher.iv + cipher.doFinal(Base64.decode(args.getString("Data"), Base64.NO_WRAP))
        val out = file.startWrite()
        try { out.write(sealed); file.finishWrite(out) }
        catch (e: Exception) { file.failWrite(out); throw e }
        return ""
    }

    private fun digest(b: ByteArray) = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }
    private fun packageInfo(c: Context, name: String) =
        c.packageManager.getPackageInfo(name, PackageManager.GET_SIGNING_CERTIFICATES)
    @Suppress("DEPRECATION")
    private fun signer(info: android.content.pm.PackageInfo): String? {
        val signatures = info.signingInfo?.apkContentsSigners ?: info.signatures
        return signatures?.singleOrNull()?.let { digest(it.toByteArray()) }
    }

    // PackageManager needs a reopenable path. Inspect only the bytes
    // already validated and fsynced in this session, never a mutable URI.
    @Suppress("DEPRECATION")
    fun archiveIdentity(c: Context, session: android.content.pm.PackageInstaller.Session): String? {
        val file = File(c.cacheDir, "verified.apk")
        return try {
            session.openRead("base.apk").use { input ->
                file.outputStream().use { input.copyTo(it) }
            }
            val info = c.packageManager.getPackageArchiveInfo(file.absolutePath,
                PackageManager.GET_SIGNING_CERTIFICATES or PackageManager.GET_SIGNATURES) ?: return null
            signer(info)?.let { "${info.packageName}/$it" }
        } catch (_: Exception) {
            null
        } finally { file.delete() }
    }

    fun remember(c: Context, task: String, ref: String) {
        c.getSharedPreferences("installs", Context.MODE_PRIVATE).edit().putString(task, ref).apply()
        if (PluginHost.activity != null) PluginHost.emit("gittrove", "installed", null)
    }
    private fun installed(c: Context, args: JSONObject): JSONObject {
        val refs = c.getSharedPreferences("installs", Context.MODE_PRIVATE)
        val result = JSONObject()
        val ids = args.optJSONArray("Tasks") ?: return result
        for (i in 0 until ids.length()) {
            val id = ids.getString(i)
            val ref = refs.getString(id, null) ?: continue
            runCatching {
                val info = packageInfo(c, ref.substringBefore('/'))
                if (signer(info) == ref.substringAfter('/')) {
                    result.put(id, JSONObject().put("Package", info.packageName)
                        .put("Version", info.versionName.orEmpty()).put("Code", info.longVersionCode))
                }
            }
        }
        return result
    }

    private fun alerts(c: Context, args: JSONObject): String {
        val nm = c.getSystemService(NotificationManager::class.java)
        val prefs = c.getSharedPreferences(channel, Context.MODE_PRIVATE)
        val items = args.getJSONObject("Items")
        val title = args.getString("Title")
        if (items.length() > 0) nm.createNotificationChannel(NotificationChannel(channel, title, NotificationManager.IMPORTANCE_DEFAULT))
        val enabled = nm.areNotificationsEnabled() && nm.getNotificationChannel(channel)?.importance != NotificationManager.IMPORTANCE_NONE
        for (n in nm.activeNotifications) {
            if (n.notification.channelId == channel && (!enabled || !items.has(n.tag))) nm.cancel(n.tag, n.id)
        }
        if (enabled) for (key in items.keys()) {
            if (prefs.contains(key)) continue
            val intent = Intent(c, MyGoActivity::class.java).setAction("dev.mygo.UPDATE")
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .setData(Uri.Builder().scheme("gittrove").authority("updates").appendPath(key).build())
            val notification = Notification.Builder(c, channel).setSmallIcon(android.R.drawable.stat_notify_sync)
                .setContentTitle(title).setContentText(items.getString(key)).setAutoCancel(true)
                .setContentIntent(PendingIntent.getActivity(c, 0, intent, PendingIntent.FLAG_IMMUTABLE)).build()
            if (prefs.edit().putBoolean(key, true).commit()) nm.notify(key, 1, notification)
        }
        val click = pending
        if (click != null) pending = null
        return click.orEmpty()
    }
    fun call(method: String, args: JSONObject, reply: PluginReply) {
        val c = PluginHost.context
        io.execute {
            try {
                reply.success(when (method) {
                    "vault" -> vault(c, args)
                    "installed" -> installed(c, args)
                    else -> alerts(c, args)
                })
            } catch (_: Exception) { reply.failure(PluginFailure("unavailable")) }
        }
    }
}
