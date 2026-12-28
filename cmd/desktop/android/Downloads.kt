package dev.mygo

import android.content.Intent
import android.content.ClipData
import android.content.ContentResolver
import android.content.ContentUris
import android.content.ContentValues
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.system.Os
import android.provider.MediaStore
import android.provider.MediaStore.MediaColumns as Col
import android.util.Log
import org.json.JSONObject
import java.util.concurrent.Executors

// A single provider operation at a time. Copies and verification run on the
// existing Go writer, never on this executor or the Activity's main thread.
internal object Downloads {
    private val io = Executors.newSingleThreadExecutor()
    private val resolver get() = PluginHost.context.contentResolver
    private val collection = MediaStore.Downloads.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
    private const val folder = "Download/GitTrove/"
    private val fields = arrayOf(Col._ID, Col.OWNER_PACKAGE_NAME, Col.RELATIVE_PATH,
        Col.DISPLAY_NAME, Col.IS_PENDING, Col.DATE_EXPIRES, Col.VOLUME_NAME)

    fun call(args: JSONObject, reply: PluginReply) {
        io.execute {
            val op = args.getString("Action")
            try {
                val result = perform(op, args.getJSONObject("Target"))
                Log.i("GitTrove", "media op=$op uri=${result.optString("URI")} pending=${result.optBoolean("Pending")} expires=${result.optLong("Expires")}")
                reply.success(result)
            } catch (e: Exception) {
                Log.w("GitTrove", "media op=$op failed=${e.javaClass.simpleName}")
                reply.failure(PluginFailure("media_failed"))
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun query(uri: Uri, selection: String?, values: Array<String>?) =
        if (Build.VERSION.SDK_INT >= 30) {
            val args = Bundle().apply {
                putInt(MediaStore.QUERY_ARG_MATCH_PENDING, MediaStore.MATCH_INCLUDE)
                if (selection != null) {
                    putString(ContentResolver.QUERY_ARG_SQL_SELECTION, selection)
                    putStringArray(ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS, values)
                }
            }
            resolver.query(uri, fields, args, null)
        } else {
            resolver.query(MediaStore.setIncludePending(uri), fields, selection, values, null)
        } ?: error("no cursor")

    // Once registered, never search for an alternative item by display name.
    private fun inspect(registered: String, temporary: String): JSONObject {
        val byName = registered.isEmpty()
        val uri = if (byName) collection else Uri.parse(registered).also {
            require(ContentUris.withAppendedId(collection, ContentUris.parseId(it)) == it)
        }
        val selection = if (byName) "${Col.DISPLAY_NAME}=? AND ${Col.RELATIVE_PATH}=?" else null
        val values = if (byName) arrayOf(temporary, folder) else null
        query(uri, selection, values).use { rows ->
            if (!rows.moveToFirst()) {
                if (byName) return JSONObject()
                // A filtered cursor or unavailable volume is not proof of loss.
                check(MediaStore.VOLUME_EXTERNAL_PRIMARY in MediaStore.getExternalVolumeNames(PluginHost.context))
                val id = ContentUris.parseId(uri).toString()
                query(collection, "${Col._ID}=? OR ${Col.DISPLAY_NAME}=?", arrayOf(id, temporary)).use {
                    check(!it.moveToFirst())
                }
                try {
                    resolver.openFileDescriptor(uri, "r")?.close()
                    error("missing row still readable")
                } catch (_: java.io.FileNotFoundException) {
                    return JSONObject().put("Missing", true)
                }
            }
            check(rows.count == 1)
            val actual = ContentUris.withAppendedId(collection, rows.getLong(0))
            check(rows.getString(1) == PluginHost.context.packageName)
            check(rows.getString(6) == MediaStore.VOLUME_EXTERNAL_PRIMARY)
            val name = rows.getString(3)
            val pending = rows.getInt(4) == 1
            if (byName) check(pending && name == temporary) else check(actual == uri)
            val path = rows.getString(2)
            if (path.trimEnd('/') != folder.trimEnd('/')) {
                check(!byName && !pending && path.isNotBlank())
                // Report relocation without granting access to the new path.
                return JSONObject().put("Moved", true)
            }
            return JSONObject().put("URI", actual.toString()).put("Name", name)
                .put("Pending", pending).put("Expires", rows.getLong(5))
        }
    }

    // Android 10 may add a suffix only to the backing file. Choose an
    // available display name here and still re-query after both updates.
    private fun availableName(file: String): String {
        val extension = file.substringAfterLast('.', "").let { if (it.isEmpty()) "" else ".$it" }
        val stem = file.removeSuffix(extension)
        val selection = "${Col.DISPLAY_NAME}=? AND ${Col.RELATIVE_PATH}=?"
        var name = file
        var index = 1
        while (query(collection, selection, arrayOf(name, folder)).use { it.moveToFirst() }) {
            name = "$stem (${index++})$extension"
        }
        return name
    }

    fun published(target: JSONObject): Uri {
        val row = perform("find", target)
        check(!row.getBoolean("Pending") && row.getString("Name") == target.getString("Name"))
        return Uri.parse(row.getString("URI"))
    }

    private fun perform(op: String, target: JSONObject): JSONObject {
        require(target.getString("Volume") == MediaStore.VOLUME_EXTERNAL_PRIMARY)
        require(target.getString("Folder") == folder)
        val file = target.getString("OriginalName")
        val token = target.getString("Token")
        // Published history keeps its URI, without the discarded staging token.
        val saved = target.getString("URI").isNotEmpty() && !target.getBoolean("Intent")
        require(token.isNotEmpty() || (saved && op in listOf("find", "read", "share")))
        require(file.isNotEmpty() && '/' !in file && '\\' !in file)
        val suffix = file.substringAfterLast('.', "")
        val temporary = "GitTrove-$token" + if (suffix.isEmpty()) "" else ".$suffix"
        val registered = target.getString("URI")
        if (op == "insert") {
            check(registered.isEmpty())
            val values = ContentValues().apply {
                put(Col.DISPLAY_NAME, temporary)
                put(Col.RELATIVE_PATH, folder)
                put(Col.IS_PENDING, 1)
            }
            val created = checkNotNull(resolver.insert(collection, values))
            return inspect(created.toString(), temporary).also {
                check(it.getBoolean("Pending") && it.getString("Name") == temporary)
            }
        }
        val row = inspect(registered, temporary)
        if (op == "find") return row
        val uri = Uri.parse(row.getString("URI"))
        val name = row.getString("Name")
        val expected = target.getString("Name").ifEmpty { temporary }
        check(uri.toString() == registered && name == expected)
        if (op == "share") {
            check(!row.getBoolean("Pending"))
            val activity = checkNotNull(PluginHost.activity)
            val share = Intent(Intent.ACTION_SEND).apply {
                type = resolver.getType(uri) ?: "application/octet-stream"
                putExtra(Intent.EXTRA_STREAM, uri)
                clipData = ClipData.newUri(resolver, name, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            activity.startActivity(Intent.createChooser(share, null))
            return row
        }
        if (op != "read") check(row.getBoolean("Pending"))
        when (op) {
            "read", "write" -> {
                val mode = if (op == "read") "r" else "rwt"
                checkNotNull(resolver.openFileDescriptor(uri, mode)).use { fd ->
                    if (op == "write") {
                        val stat = Os.fstatvfs(fd.fileDescriptor)
                        row.put("Available", stat.f_bavail * stat.f_frsize)
                        row.put("Emulated", Environment.isExternalStorageEmulated())
                    }
                    return row.put("FD", fd.detachFd())
                }
            }
            "rename" -> {
                check(name == temporary)
                val values = ContentValues().apply { put(Col.DISPLAY_NAME, availableName(file)) }
                check(resolver.update(uri, values, null, null) == 1)
            }
            "release" -> {
                check(target.getBoolean("Intent") && name != temporary)
                val values = ContentValues().apply { put(Col.IS_PENDING, 0) }
                check(resolver.update(uri, values, null, null) == 1)
            }
            "delete" -> {
                check(!target.getBoolean("Intent"))
                check(resolver.delete(uri, null, null) == 1)
                return JSONObject()
            }
            else -> error("invalid operation")
        }
        return inspect(registered, temporary)
    }
}
