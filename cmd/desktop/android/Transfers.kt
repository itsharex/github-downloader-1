package dev.mygo

import android.annotation.TargetApi
import android.app.*
import android.app.job.*
import android.content.*
import android.content.pm.ServiceInfo
import android.net.*
import android.net.NetworkCapabilities.*
import android.os.*
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject

private const val TAG = "GitTrove"
private const val TICKET = "ticket"
private const val CHANNEL = "transfers"
private const val PAUSE = "dev.mygo.PAUSE"

private fun networkRequest() = NetworkRequest.Builder()
    .removeCapability(NET_CAPABILITY_NOT_VPN)
    .addCapability(NET_CAPABILITY_INTERNET).build()

private class Lease(val ticket: JSONObject, val service: Service, val params: JobParameters?) {
    val id = ticket.getInt("Job")
    var assigned = params?.network
    var route: Path? = null
    val pause = PendingIntent.getBroadcast(service, id,
        Intent(service, TransferPause::class.java).setAction(PAUSE)
            .setData(Uri.Builder().scheme("transfer").authority(ticket.getString("ID"))
                .appendPath(ticket.getInt("Generation").toString()).appendPath(id.toString()).build()),
        PendingIntent.FLAG_IMMUTABLE)

    private fun open(action: String) = PendingIntent.getActivity(service, id,
        Intent(service, MyGoActivity::class.java).setAction("dev.mygo.TASK")
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
            .setData(Uri.Builder().scheme("transfer").authority(ticket.getString("ID"))
                .appendPath(ticket.getInt("Generation").toString()).appendPath(id.toString())
                .appendPath(action).build()), PendingIntent.FLAG_IMMUTABLE)

    var locked = false
    fun notification(text: String = ticket.getString("Preparing")): Notification {
        val manager = service.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL,
            ticket.getString("Channel"), NotificationManager.IMPORTANCE_LOW))
        return Notification.Builder(service, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle(ticket.getString("Name")).setContentText(text)
            .setOnlyAlertOnce(true).setOngoing(true)
            .setContentIntent(open("open"))
            .apply {
                if (!locked) {
                    addAction(Notification.Action.Builder(null, ticket.getString("PauseLabel"), pause).build())
                    addAction(Notification.Action.Builder(null, ticket.optString("CancelLabel", service.getString(android.R.string.cancel)), open("confirm")).build())
                }
            }
            .build()
    }

    fun emit(action: String, path: Path? = null, epoch: Long = 0) {
        PluginHost.emit("gittrove", "transfer", JSONObject(ticket.toString())
            .put("Action", action).put("Epoch", epoch)
            .put("Default", path?.default?.json()).put("Assigned", path?.assigned?.json()))
    }
}

private data class Link(val network: Network, val vpn: Boolean, val wifi: Boolean,
    val cellular: Boolean, val metered: Boolean, val usable: Boolean) {
    fun json() = JSONObject().put("Handle", network.networkHandle).put("VPN", vpn)
        .put("WiFi", wifi).put("Cellular", cellular).put("Usable", usable)
}
private data class Path(val default: Link?, val assigned: Link?)

// JobService, Service, network callbacks and plugin calls all run on the main looper.
internal object Transfers {
    private val leases = mutableMapOf<Int, Lease>()
    private val starting = mutableSetOf<Int>()
    private val stoppedBeforeReady = mutableListOf<JSONObject>()
    private var ready = false
    private var pendingOpen: JSONObject? = null

    // A notification can only navigate. Confirmation rechecks the live job in Go.
    fun open(intent: Intent) {
        val uri = intent.data ?: return
        val parts = uri.pathSegments
        if (uri.scheme != "transfer" || parts.size != 3 || parts[2] !in listOf("open", "confirm")) return
        val event = JSONObject().put("ID", uri.authority)
            .put("Generation", parts[0].toIntOrNull() ?: return)
            .put("Job", parts[1].toIntOrNull() ?: return).put("Action", parts[2])
        if (ready) PluginHost.emit("gittrove", "transfer", event) else pendingOpen = event
    }

    private fun requestNotifications() {
        if (Build.VERSION.SDK_INT < 33) return
        val activity = PluginHost.activity ?: return
        val key = android.Manifest.permission.POST_NOTIFICATIONS
        val prefs = activity.getSharedPreferences(CHANNEL, Context.MODE_PRIVATE)
        if (!prefs.getBoolean(key, false) && activity.checkSelfPermission(key) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
            prefs.edit().putBoolean(key, true).apply()
            activity.requestPermissions(arrayOf(key), 101)
        }
    }
    private var epoch = 0L
    private val blocked = mutableSetOf<Network>()
    private val cm get() = PluginHost.context.getSystemService(ConnectivityManager::class.java)
    private val scheduler get() = PluginHost.context.getSystemService(JobScheduler::class.java)

    private fun link(n: Network?): Link? {
        val caps = cm.getNetworkCapabilities(n ?: return null) ?: return null
        return with(caps) {
            Link(n, hasTransport(TRANSPORT_VPN), hasTransport(TRANSPORT_WIFI),
                hasTransport(TRANSPORT_CELLULAR), !hasCapability(NET_CAPABILITY_NOT_METERED),
                n !in blocked && hasCapability(NET_CAPABILITY_INTERNET) &&
                    hasCapability(NET_CAPABILITY_NOT_SUSPENDED) && hasCapability(NET_CAPABILITY_VALIDATED))
        }
    }

    private fun eligible(): Boolean {
        if (PluginHost.activity?.hasWindowFocus() != true) return false
        val route = link(cm.activeNetwork) ?: return false
        return route.usable && route.wifi && !route.cellular && !route.metered && !route.vpn
    }

    private var monitoring = false
    private var online = false
    private val opportunities = object : ConnectivityManager.NetworkCallback() {
        override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
            val next = eligible()
            if (next && !online) PluginHost.emit("gittrove", "opportunity", null)
            online = next
        }
        override fun onLost(network: Network) { online = false }
    }

    private fun refresh() {
        if (!ready || leases.isEmpty()) return
        val default = link(cm.activeNetwork)
        val changes = leases.values.mapNotNull { lease ->
            val assigned = if (lease.params == null) default else link(lease.assigned)
            val allowed = !lease.ticket.optBoolean("Automatic") ||
                (assigned != null && assigned.wifi && !assigned.vpn && !assigned.metered && !assigned.cellular)
            val path = Path(default, assigned.takeIf { allowed })
            if (lease.route == path) null else lease to path
        }
        if (changes.isEmpty()) return
        if (changes.any { it.first.route != null } || epoch == 0L) epoch++
        for ((lease, path) in changes) {
            lease.route = path
            Log.i(TAG, "path job=${lease.id} epoch=$epoch $path")
            lease.emit("grant", path, epoch)
        }
    }

    private class Observer : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = refresh()
        override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) = refresh()
        override fun onBlockedStatusChanged(network: Network, value: Boolean) {
            if (value) blocked.add(network) else blocked.remove(network)
            refresh()
        }
        override fun onLost(network: Network) {
            blocked.remove(network)
            refresh()
        }
    }
    private val defaults = Observer()
    private val networks = Observer()

    fun begin(service: Service, ticket: JSONObject, params: JobParameters?, started: Long) {
        val lease = Lease(ticket, service, params)
        val notification = lease.notification()
        if (params != null && Build.VERSION.SDK_INT >= 34) {
            (service as JobService).setNotification(params, lease.id, notification,
                JobService.JOB_END_NOTIFICATION_POLICY_REMOVE)
        } else if (params == null) {
            service.startForeground(lease.id, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        }
        Log.i(TAG, "notification job=${lease.id} ms=${SystemClock.elapsedRealtime()-started} uidt=${params!=null && !ticket.optBoolean("Automatic")} ready=$ready")
        HostImpl.startHeadless(service.applicationContext)
        if (leases.isEmpty()) {
            val handler = Handler(Looper.getMainLooper())
            cm.registerDefaultNetworkCallback(defaults, handler)
            cm.registerNetworkCallback(networkRequest(), networks, handler)
        }
        leases[lease.id] = lease
        refresh()
    }

    fun changed(params: JobParameters) {
        val lease = leases[params.jobId] ?: return
        lease.assigned = params.network
        refresh()
    }

    fun stop(id: Int, system: Boolean, reschedule: Boolean = false): Boolean {
        val lease = leases.remove(id) ?: return false
        Log.i(TAG, "end job=$id system=$system reschedule=$reschedule")
        lease.pause.cancel()
        if (leases.isEmpty()) {
            cm.unregisterNetworkCallback(defaults)
            cm.unregisterNetworkCallback(networks)
            blocked.clear()
        }
        if (reschedule) {
            // Revoke the old path now. Only a fresh onStartJob may supply a network.
            if (ready) {
                lease.emit("grant", epoch = ++epoch)
                epoch++ // The initial path of a new lease uses the current epoch.
            }
        } else if (system) {
            rejected(lease.ticket)
        } else if (lease.params != null) {
            (lease.service as JobService).jobFinished(lease.params, false)
        } else {
            val next = leases.values.firstOrNull { it.params == null }
            if (next != null) {
                lease.service.startForeground(next.id, next.notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
            } else {
                lease.service.stopForeground(Service.STOP_FOREGROUND_REMOVE)
                if (starting.isEmpty()) lease.service.stopSelf()
            }
        }
        if (lease.params == null || Build.VERSION.SDK_INT < 34) lease.service.getSystemService(NotificationManager::class.java).cancel(id)
        return reschedule
    }

    fun rejected(ticket: JSONObject) {
        if (ready) PluginHost.emit("gittrove", "transfer", ticket.put("Action", "stopped"))
        else stoppedBeforeReady.add(ticket)
    }

    fun destroy(service: Service) {
        leases.values.filter { it.service === service }.forEach { stop(it.id, true) }
    }

    fun pause(intent: Intent) {
        if (intent.action != PAUSE) return
        val data = intent.data ?: return
        val lease = leases[data.lastPathSegment?.toIntOrNull()] ?: return
        if (data.authority != lease.ticket.getString("ID") ||
            data.pathSegments.first() != lease.ticket.getInt("Generation").toString()) return
        if (ready) lease.emit("pause") else {
            rejected(lease.ticket)
            stop(lease.id, false)
        }
    }

    fun startService(service: Service, ticket: JSONObject, started: Long) {
        if (starting.remove(ticket.getInt("Job"))) begin(service, ticket, null, started)
        else if (leases.isEmpty()) service.stopSelf()
    }

    private fun schedule(ticket: JSONObject): Boolean {
        if (PluginHost.activity?.hasWindowFocus() != true) return false
        val context = PluginHost.context
        val id = ticket.getInt("Job")
        if (ticket.optBoolean("Automatic")) {
            val request = NetworkRequest.Builder().addTransportType(TRANSPORT_WIFI)
                .addCapability(NET_CAPABILITY_INTERNET).addCapability(NET_CAPABILITY_NOT_METERED).build()
            val job = JobInfo.Builder(id, ComponentName(context, TransferJob::class.java))
                .setRequiredNetwork(request)
                .setExtras(PersistableBundle().apply { putString(TICKET, ticket.toString()) }).build()
            return scheduler.schedule(job) == JobScheduler.RESULT_SUCCESS
        }
        if (Build.VERSION.SDK_INT >= 34) {
            if (!scheduler.canRunUserInitiatedJobs()) return false
            val extras = PersistableBundle().apply { putString(TICKET, ticket.toString()) }
            val job = JobInfo.Builder(id, ComponentName(context, TransferJob::class.java))
                .setUserInitiated(true).setRequiredNetwork(networkRequest())
                .setEstimatedNetworkBytes(ticket.getLong("Size"), 0)
                .setExtras(extras).build()
            return scheduler.schedule(job) == JobScheduler.RESULT_SUCCESS
        }
        val intent = Intent(context, TransferService::class.java).putExtra(TICKET, ticket.toString())
        context.startForegroundService(intent) ?: return false
        starting.add(id)
        return true
    }

    fun call(method: String, args: JSONObject, reply: PluginReply) {
        val id = args.optInt("Job")
        when (method) {
            "eligible" -> return reply.success(eligible())
            "monitor" -> {
                val enabled = args.getBoolean("Enabled")
                if (enabled != monitoring) {
                    if (enabled) cm.registerDefaultNetworkCallback(opportunities, Handler(Looper.getMainLooper()))
                    else cm.unregisterNetworkCallback(opportunities)
                    monitoring = enabled
                    online = eligible()
                }
            }
            "requestAlerts" -> requestNotifications()
            "startup" -> {
                val pending = mutableSetOf<Int>()
                run {
                    scheduler.allPendingJobs.filter { it.service.className == TransferJob::class.java.name }
                        .forEach { pending.add(it.id) }
                    leases.keys.forEach { pending.add(it) }
                }
                val lastStop = if (Build.VERSION.SDK_INT >= 30)
                    PluginHost.context.getSystemService(ActivityManager::class.java)
                        .getHistoricalProcessExitReasons(null, 0, 0)
                        .filter { it.reason == ApplicationExitInfo.REASON_USER_REQUESTED ||
                            it.reason == ApplicationExitInfo.REASON_USER_STOPPED }
                        .maxOfOrNull { it.timestamp } ?: 0L else 0L
                Log.i(TAG, "startup pending=$pending stop=$lastStop activity=${PluginHost.activity!=null}")
                return reply.success(JSONObject().put("Pending", JSONArray(pending)).put("StoppedAt", lastStop))
            }
            "ready" -> {
                ready = true
                pendingOpen?.let { PluginHost.emit("gittrove", "transfer", it) }
                pendingOpen = null
                Log.i(TAG, "ready activity=${PluginHost.activity!=null}")
                stoppedBeforeReady.forEach { rejected(it) }
                stoppedBeforeReady.clear()
                refresh()
            }
            "schedule" -> {
                if (!schedule(args)) return reply.failure(PluginFailure("not_eligible"))
                if (!args.optBoolean("Automatic")) requestNotifications()
            }
            "notifications" -> PluginHost.activity?.let {
                it.startActivity(Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, it.packageName))
            }
            "finish", "pause" -> {
                starting.remove(id)
                if (id in leases) stop(id, false)
                else scheduler.cancel(id)
            }
            "progress" -> leases[id]?.let {
                it.locked = args.optBoolean("Locked")
                it.service.getSystemService(NotificationManager::class.java)
                    .notify(id, it.notification(args.getString("Text")))
            }
            else -> return reply.failure(PluginFailure("unknown_method"))
        }
        reply.success(null)
    }
}

class TransferJob : JobService() {
    override fun onStartJob(params: JobParameters): Boolean {
        val started = SystemClock.elapsedRealtime()
        val ticket = JSONObject(params.extras.getString(TICKET)!!)
        if (ticket.optBoolean("Automatic")) {
            if (Build.VERSION.SDK_INT >= 34 && params.isUserInitiatedJob) return false
            Transfers.begin(this, ticket, params, started)
            return true
        }
        if (Build.VERSION.SDK_INT < 34) return false
        val permitted = getSystemService(JobScheduler::class.java).canRunUserInitiatedJobs()
        Log.i(TAG, "start job=${params.jobId} userInitiated=${params.isUserInitiatedJob} permitted=$permitted")
        if (!params.isUserInitiatedJob || !permitted) {
            Transfers.rejected(ticket)
            return false
        }
        Transfers.begin(this, ticket, params, started)
        return true
    }

    override fun onNetworkChanged(params: JobParameters) = Transfers.changed(params)
    override fun onStopJob(params: JobParameters): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            Log.i(TAG, "stop job=${params.jobId} reason=${params.stopReason}")
            return Transfers.stop(params.jobId, true,
                params.stopReason == JobParameters.STOP_REASON_CONSTRAINT_CONNECTIVITY)
        }
        return Transfers.stop(params.jobId, true)
    }
    override fun onDestroy() {
        Transfers.destroy(this)
        super.onDestroy()
    }
}

class TransferService : Service() {
    override fun onBind(intent: Intent): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val started = SystemClock.elapsedRealtime()
        val ticket = intent?.getStringExtra(TICKET)
        if (ticket != null) Transfers.startService(this, JSONObject(ticket), started)
        else stopSelf(startId)
        return START_NOT_STICKY
    }
    override fun onDestroy() {
        Transfers.destroy(this)
        super.onDestroy()
    }
}

class TransferPause : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) = Transfers.pause(intent)
}
