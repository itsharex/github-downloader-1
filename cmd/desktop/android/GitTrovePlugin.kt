package dev.mygo

import android.animation.Animator
import android.animation.AnimatorListenerAdapter
import android.content.Intent
import android.graphics.Color
import android.os.Build
import android.view.View
import android.view.ViewGroup
import org.json.JSONArray
import org.json.JSONObject

class GitTrovePlugin : MyGoPlugin {
    init {
        PluginHost.onIntent = ::groupShare
    }

    // MyGo dispatches each distinct ClipData item separately. Collapse text
    // and web links before dispatch, while the original Intent is available.
    private fun groupShare(intent: Intent) {
        if (intent.action == "dev.mygo.UPDATE") {
            MobileData.open(intent)
            intent.action = null
            intent.data = null
            return
        }
        if (intent.action == "dev.mygo.TASK") {
            Transfers.open(intent)
            intent.action = null
            intent.data = null
            return
        }
        if (intent.action != Intent.ACTION_SEND && intent.action != Intent.ACTION_SEND_MULTIPLE) return
        if (intent.action != Intent.ACTION_SEND || intent.type != "text/plain") {
            intent.action = null
            return
        }
        val share = SharedText(intent.getCharSequenceExtra(Intent.EXTRA_TEXT), intent.dataString)
        intent.clipData?.let { clip ->
            repeat(clip.itemCount) {
                val item = clip.getItemAt(it)
                share.add(item.text, item.uri?.toString())
            }
        }
        val parts = linkedSetOf<String>()
        share.send { text, link ->
            if (text.isNotBlank()) parts.add(text)
            if (link.isNotBlank()) parts.add(link)
        }
        intent.clipData = null
        intent.setDataAndType(null, "text/plain")
        intent.removeExtra(Intent.EXTRA_STREAM)
        intent.putExtra(Intent.EXTRA_TEXT, parts.joinToString("\n"))
    }

    private var darkBars = false
    private fun tintToolbar(page: Navigation.Page) {
        val bar = page.toolbar ?: return
        val ink = Color.parseColor(if (darkBars) "#F3F4F6" else "#111827")
        bar.setBackgroundColor(Color.parseColor(if (darkBars) "#101526" else "#EDF2FF"))
        bar.setTitleTextColor(ink)
        bar.setNavigationIconTint(ink)
    }

    // With the previous SurfaceView hidden at the end of a push, Android
    // can leave its cutout over the toolbar. Recompute the visible region after the transition.
    private val repaintBar = object : ViewGroup.OnHierarchyChangeListener {
        override fun onChildViewAdded(parent: View, child: View) {
            val page = (parent as Navigation.Stack).pages.lastOrNull() ?: return
            val bar = page.toolbar ?: return
            // An explicitly empty title lets the MyGo search field share the back row.
            if (page.view === child && bar.title.isNullOrEmpty()) {
                page.view.removeView(bar)
                page.toolbar = null
                return
            }
            tintToolbar(page)
            child.animate().setListener(object : AnimatorListenerAdapter() {
                override fun onAnimationEnd(animation: Animator) {
                    child.animate().setListener(null)
                    child.post { parent.requestTransparentRegion(child) }
                }
            })
        }

        override fun onChildViewRemoved(parent: View, child: View) = Unit
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "device" -> reply.success(JSONObject()
                .put("api", Build.VERSION.SDK_INT)
                .put("abis", JSONArray(Build.SUPPORTED_ABIS.toList()))
                .put("directory", PluginHost.context.noBackupFilesDir.absolutePath))
            "barColors" -> {
                darkBars = args.getBoolean("Dark")
                Navigation.tabs.values.forEach { tabs ->
                    tabs.stacks.forEach { stack ->
                        stack.setOnHierarchyChangeListener(repaintBar)
                        stack.pages.forEach(::tintToolbar)
                    }
                }
                reply.success(null)
            }
            "installPermission", "install", "installSettings", "installState", "installLeave" -> Install.call(method, args, reply)
            "vault", "installed", "alerts" -> MobileData.call(method, args, reply)
            "media" -> Downloads.call(args, reply)
            else -> Transfers.call(method, args, reply)
        }
    }
}
