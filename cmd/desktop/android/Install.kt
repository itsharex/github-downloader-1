package dev.mygo

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.storage.StorageManager
import android.system.ErrnoException
import android.system.OsConstants
import android.provider.Settings
import android.util.AtomicFile
import org.json.JSONObject
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.security.MessageDigest
import java.util.concurrent.Executors

class InstallResult : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) = Install.result(context, intent)
}

// One explicit operation at a time. Keep only the active session or its
// terminal status. A callback may start this process without an Activity.
internal object Install {
    private val io = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private var visible: String? = null
    private var pending: Intent? = null
    private var writing = false

    private fun record(c: Context) = AtomicFile(File(c.noBackupFilesDir, "install.json"))
    private fun read(c: Context): JSONObject = try {
        JSONObject(String(record(c).readFully(), Charsets.UTF_8))
    } catch (_: FileNotFoundException) {
        JSONObject()
    }

    private fun save(c: Context, state: JSONObject, status: String) {
        try {
            persist(c, state, status)
        } catch (_: IOException) {
            // Failure to record a result must never be reported as success.
            state.put("Status", if (status == "writing") "space" else "unknown")
        }
        if (PluginHost.activity != null) PluginHost.emit("gittrove", "installation", state)
    }

    private fun persist(c: Context, state: JSONObject, status: String) {
        state.put("Status", status)
        val file = record(c)
        val out = file.startWrite()
        try {
            out.write(state.toString().toByteArray())
            file.finishWrite(out)
        } catch (e: Exception) {
            file.failWrite(out)
            throw e
        }
    }

    private fun confirm(c: Context, state: JSONObject) {
        val activity = PluginHost.activity
        val next = pending
        if (activity == null || !activity.hasWindowFocus() || visible != state.optString("Task") || next == null) {
            save(c, state, "continue")
            return
        }
        try {
            activity.startActivity(next)
            pending = null
            save(c, state, "confirming")
        } catch (_: Exception) {
            save(c, state, "continue")
        }
    }

    @Suppress("DEPRECATION")
    fun result(c: Context, intent: Intent) {
        val state = read(c)
        val id = state.optInt("Session", -1)
        if (id < 0 || intent.data != callback(id) ||
            intent.getIntExtra(PackageInstaller.EXTRA_SESSION_ID, -1) != id) return
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            pending = intent.getParcelableExtra(Intent.EXTRA_INTENT)
            confirm(c, state)
            return
        }
        pending = null
        state.remove("Session")
        save(c, state, when (status) {
            PackageInstaller.STATUS_SUCCESS -> {
                val ref = state.optString("VerifiedPackage")
                if (ref.isNotEmpty()) MobileData.remember(c, state.getString("Task"), ref)
                "success"
            }
            PackageInstaller.STATUS_FAILURE_ABORTED -> "canceled"
            PackageInstaller.STATUS_FAILURE_CONFLICT -> "conflict"
            PackageInstaller.STATUS_FAILURE_STORAGE -> "space"
            PackageInstaller.STATUS_FAILURE_BLOCKED -> "blocked"
            PackageInstaller.STATUS_FAILURE_INVALID, PackageInstaller.STATUS_FAILURE_INCOMPATIBLE -> "invalid"
            else -> "failed"
        })
    }

    private fun callback(id: Int) = Uri.parse("gittrove-install://session/$id")

    fun call(method: String, args: JSONObject, reply: PluginReply) {
        val c = PluginHost.context
        val pm = c.packageManager
        val installer = pm.packageInstaller
        val task = args.optString("Task")
        if (method == "installPermission") return reply.success(pm.canRequestPackageInstalls())
        if (method == "installLeave") {
            if (task == visible) visible = null
            return reply.success(null)
        }
        if (method == "installSettings") {
            val page = Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + c.packageName))
            checkNotNull(PluginHost.activity).startActivity(page)
            return reply.success(null)
        }
        val state = read(c)
        val id = state.optInt("Session", -1)
        if (id >= 0 && !writing && (installer.getSessionInfo(id) == null ||
            state.optString("Status") == "writing" || state.optString("Status") == "continue" && pending == null)) {
            runCatching { installer.abandonSession(id) }
            state.remove("Session")
            pending = null
            save(c, state, "unknown")
        }
        if (method == "installState") return reply.success(state)
        visible = task
        if (state.has("Session")) {
            if (task != state.optString("Task")) return reply.success(JSONObject().put("Task",task).put("Status","busy"))
            if (pending != null) confirm(c, state)
            return reply.success(state)
        }
        val op = JSONObject().put("Task", task)
        if (!pm.canRequestPackageInstalls()) return reply.success(op.put("Status", "permission"))
        val size = args.getLong("Size")
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
        params.setSize(size)
        if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_REQUIRED)
        if (writing) return reply.success(op.put("Status", "busy"))
        writing = true
        reply.success(op.put("Status", "writing"))
        io.execute {
            var sessionId = -1
            var verified: String? = null
            var problem = "failed"
            try {
                val target = args.getJSONObject("Target")
                val uri = Downloads.published(target)
                check(target.getString("OriginalName").endsWith(".apk", true))
                checkNotNull(c.contentResolver.openFileDescriptor(uri, "r")).use { fd ->
                    sessionId = installer.createSession(params)
                    val current = sessionId
                    main.post { save(c, op.put("Session", current), "writing") }
                    installer.openSession(current).use { session ->
                        val hash = MessageDigest.getInstance("SHA-256")
                        var total = 0L
                        session.openWrite("base.apk", 0, size).use { out ->
                            android.os.ParcelFileDescriptor.AutoCloseInputStream(fd).use { input ->
                                val buf = ByteArray(128 * 1024)
                                while (true) {
                                    val n = input.read(buf)
                                    if (n < 0) break
                                    total += n
                                    check(total <= size)
                                    hash.update(buf, 0, n)
                                    out.write(buf, 0, n)
                                }
                            }
                            problem = "changed"
                            check(total == size && hash.digest().joinToString("") { "%02x".format(it) } == args.getString("Digest"))
                            problem = "failed"
                            session.fsync(out)
                        }
                        verified = MobileData.archiveIdentity(c, session)
                    }
                }
                val current = sessionId
                main.post {
                    writing = false
                    try {
                        check(op.optString("Status") == "writing" && visible == task && PluginHost.activity?.hasWindowFocus() == true && pm.canRequestPackageInstalls())
                        op.put("VerifiedPackage", verified)
                        val target = Intent(c, InstallResult::class.java).setData(callback(current))
                        val flags = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
                        val sender = PendingIntent.getBroadcast(c, current, target, flags)
                        installer.openSession(current).use { it.commit(sender.intentSender) }
                        save(c, op, "confirming")
                    } catch (_: Exception) {
                        runCatching { installer.abandonSession(current) }
                        op.remove("Session")
                        save(c, op, if (op.optString("Status") == "space") "space" else "unknown")
                    }
                }
            } catch (e: Exception) {
                // createSession can fail before there is a session to report
                // STATUS_FAILURE_STORAGE. Check allocatable space before cleanup.
                val full = generateSequence<Throwable>(e) { it.cause }.any {
                    it is ErrnoException && it.errno == OsConstants.ENOSPC
                } || runCatching {
                    c.getSystemService(StorageManager::class.java)
                        .getAllocatableBytes(StorageManager.UUID_DEFAULT) < size
                }.getOrDefault(false)
                if (sessionId >= 0) runCatching { installer.abandonSession(sessionId) }
                main.post {
                    writing = false
                    op.remove("Session")
                    save(c, op, if (full) "space" else problem)
                }
            }
        }
    }
}
