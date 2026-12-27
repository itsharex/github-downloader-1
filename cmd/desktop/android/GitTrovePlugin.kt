package dev.mygo

import android.animation.Animator
import android.animation.AnimatorListenerAdapter
import android.content.Intent
import android.content.res.ColorStateList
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
        bar.setBackgroundColor(Color.parseColor(if (darkBars) "#111318" else "#FFFFFF"))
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
            // MyGo updates the bar background on theme changes, but Material
            // keeps the icon and label colors from the original Context.
            "barColors" -> {
                val dark = args.getBoolean("Dark")
                darkBars = dark
                val foreground = ColorStateList(
                    arrayOf(intArrayOf(android.R.attr.state_checked), intArrayOf()),
                    intArrayOf(Color.parseColor(if(dark) "#A5BFFF" else "#164ECA"), Color.parseColor(if (dark) "#CBD5E1" else "#475569"))
                )
                Navigation.tabs.values.forEach { tabs ->
                    tabs.stacks.forEachIndexed { i, stack ->
                        stack.setOnHierarchyChangeListener(repaintBar)
                        stack.pages.forEach(::tintToolbar)
                        val item = tabs.bar.menu.findItem(i)
                        val label = item.title
                        Navigation.setTabTitle(tabs.id, i, "")
                        item.title = label
                    }
                    tabs.bar.itemActiveIndicatorColor = ColorStateList.valueOf(Color.parseColor(if(dark) "#24365A" else "#EBF1FF"))
                    tabs.bar.setBackgroundColor(Color.parseColor(if (dark) "#111318" else "#FFFFFF"))
                    tabs.bar.itemIconTintList = foreground
                    tabs.bar.itemTextColor = ColorStateList(
                        arrayOf(intArrayOf(android.R.attr.state_checked), intArrayOf()),
                        intArrayOf(Color.parseColor(if (dark) "#A5BFFF" else "#2555D9"), foreground.defaultColor)
                    )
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
