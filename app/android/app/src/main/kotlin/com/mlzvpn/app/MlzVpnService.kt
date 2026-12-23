package com.mlzvpn.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.PowerManager
import org.json.JSONObject
import java.util.concurrent.atomic.AtomicInteger

/**
 * Foreground VpnService hosting the gomobile Go orchestrator (mlz-core.aar).
 * Passes the TUN file descriptor and VpnService.protect(fd) callback to Go so
 * sing-box/Xray can operate without routing loops.
 *
 * If the native core is absent or refuses to connect, the service closes the
 * TUN descriptor and reports a Persian error. It never marks itself connected
 * while traffic would be blackholed.
 */
class MlzVpnService : VpnService() {

    companion object {
        const val ACTION_START = "com.mlzvpn.app.START"
        const val ACTION_STOP = "com.mlzvpn.app.STOP"
        const val CHANNEL_ID = "mlz_vpn_tunnel"
        const val NOTIF_ID = 1001

        @Volatile
        var isRunning: Boolean = false
            private set

        @Volatile
        var lastError: String? = null
            private set

        @Volatile
        var isStarting: Boolean = false
            private set

        /**
         * Wave 2.7.0 start generation. Every accepted start, stop
         * and fail-closed bumps it; a start thread only acts while
         * its generation is still active. Before this, a slow start
         * thread from a cancelled attempt could close the TUN of —
         * or fail-closed — the newer attempt that replaced it, and
         * its `finally` cleared the newer attempt's isStarting.
         * Companion-level (not instance) because Android may hand a
         * fresh service instance to the next start while the old
         * thread is still alive.
         */
        private val activeGeneration = AtomicInteger(0)
        private val stateLock = Any()
        private val tunLock = Any()

        @Volatile
        private var tunInterface: ParcelFileDescriptor? = null

        // Set by a stop request; the generation check above is the
        // authority, this stays as the readable intent flag.
        @Volatile
        private var stopRequested = false

        /** Clears the in-memory error (persisted copy is the caller's). */
        fun clearLastError() {
            lastError = null
        }

        private fun isCurrent(generation: Int): Boolean =
            generation == activeGeneration.get()
    }

    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private var powerReceiver: BroadcastReceiver? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopTunnel()
                return START_NOT_STICKY
            }
            ACTION_START -> {
                val engineMode = intent.getStringExtra("engine_mode") ?: "auto"
                val countryCode = intent.getStringExtra("country_code") ?: "auto"
                val batterySaver = intent.getBooleanExtra("battery_saver", true)
                startTunnel(engineMode, countryCode, batterySaver)
            }
        }
        return START_NOT_STICKY
    }

    /**
     * Records a Persian failure where every surface can see it:
     * in-memory [lastError] (merged into getStatus), the persisted
     * copy (survives process death), refreshed tile/widget, and the
     * foreground notification text while a tunnel surface exists.
     */
    private fun recordError(message: String) {
        lastError = message
        MlzWidgetState.storeLastError(this, message)
        MlzWidgetState.refreshSurfaces(this)
        if (isRunning || isStarting) {
            try {
                updateNotification(message)
            } catch (_: Throwable) {
            }
        }
    }

    private fun startTunnel(engineMode: String, countryCode: String, batterySaver: Boolean) {
        val generation: Int
        synchronized(stateLock) {
            if (isStarting || isRunning) {
                // Wave 2.7.0: a rejected second start used to return
                // silently — the tap looked dead. Record and publish
                // the reason without disturbing the live attempt:
                // the widget/tile keep showing its truthful state,
                // the notification and getStatus carry the message,
                // and success/stop clears it again.
                recordError(
                    if (isRunning) {
                        "VPN هم‌اکنون متصل است؛ شروع دوباره انجام نشد."
                    } else {
                        "اتصال دیگری در حال انجام است؛ شروع دوباره رد شد. " +
                            "صبر کنید تا تمام شود یا آن را قطع کنید."
                    }
                )
                return
            }
            generation = activeGeneration.incrementAndGet()
            isStarting = true
        }
        stopRequested = false
        // A new attempt must not show the previous attempt's failure.
        lastError = null
        MlzWidgetState.storeLastError(this, null)
        ensureNotificationChannel()
        MlzWidgetState.publish(this, MlzWidgetState.STATE_CONNECTING, "")
        try {
            startForeground(
                NOTIF_ID,
                buildNotification(
                    MlzWidgetState.notificationTextFA(MlzWidgetState.STATE_CONNECTING)
                )
            )
        } catch (e: Throwable) {
            // Wave 2.7.0: a refused foreground start (background-start
            // restrictions, missing permission) used to crash out of
            // onStartCommand with no visible reason. Fail closed with
            // the Persian reason stored and published.
            failClosed(
                "شروع سرویس پیش‌زمینه VPN توسط سیستم‌عامل رد شد؛ اتصال انجام نشد." +
                    (e.message?.takeIf { it.isNotBlank() }?.let { " ($it)" } ?: ""),
                generation
            )
            return
        }
        if (!MlzCoreBridge.available()) {
            failClosed(
                "هسته بومی اندروید (mlz-core.aar) در این بسته وجود ندارد؛ اتصال به‌صورت امن مسدود شد.",
                generation
            )
            return
        }

        Thread {
            var tun: ParcelFileDescriptor? = null
            try {
                tun = synchronized(tunLock) { tunInterface } ?: Builder()
                    .setSession("MLZ VPN")
                    .setMtu(1360)
                    .addAddress("172.19.0.1", 30)
                    .addAddress("fdfe:dcba:9876::1", 126)
                    .addRoute("0.0.0.0", 0)
                    // IPv6 is routed into the tunnel so it cannot leak around
                    // the IPv4-only dataplane; apps fall back to IPv4.
                    .addRoute("::", 0)
                    .addDnsServer("172.19.0.2")
                    .apply {
                        // Wave 1.3.0 per-app split tunneling (own
                        // package always outside the TUN).
                        MlzSplitTunnel.applyToBuilder(this@MlzVpnService, this)
                    }
                    .establish()?.also { established ->
                        synchronized(tunLock) {
                            if (isCurrent(generation)) {
                                tunInterface = established
                            }
                        }
                    }
                if (!isCurrent(generation)) {
                    // Cancelled (and possibly replaced) while the TUN
                    // was being built: close only our own descriptor,
                    // never the newer attempt's.
                    closeTun(tun)
                    return@Thread
                }
                val fd = tun?.fd ?: -1
                if (fd < 0) {
                    throw IllegalStateException("ساخت رابط TUN توسط سیستم‌عامل رد شد.")
                }

                MlzCoreBridge.init(this, fd)
                if (!isCurrent(generation)) {
                    closeTun(tun)
                    return@Thread
                }
                MlzCoreBridge.setAutoReconnect(MlzAutoConnect.reconnectEnabled(this))
                // Wave 1.3.0: sing-box package_name rules mirror the
                // VpnService allowed/disallowed set applied above.
                try {
                    MlzCoreBridge.setSplitTunnel(
                        cacheDir.absolutePath,
                        MlzSplitTunnel.storedJson(this)
                    )
                } catch (_: Throwable) {
                    // VpnService-level split still applies; the Go rule
                    // is the second layer, not the only one.
                }
                val rawStatus = MlzCoreBridge.connect(engineMode, countryCode, batterySaver)
                if (!isCurrent(generation)) {
                    // A stop (and maybe a fresh start) superseded this
                    // attempt while connect blocked. Do not publish,
                    // do not disconnect the core a newer attempt may
                    // own, and close only our own TUN descriptor.
                    closeTun(tun)
                    return@Thread
                }
                val status = JSONObject(rawStatus)
                if (status.optBoolean("aborted", false)) {
                    // The user disconnected while connecting. This is not an
                    // error, but the stop may have raced Init, so tear down
                    // again (both calls are idempotent).
                    try {
                        MlzCoreBridge.disconnect()
                    } catch (_: Throwable) {
                    }
                    MlzCoreBridge.resetInitialized()
                    closeTun(tun)
                    MlzWidgetState.publish(
                        this, MlzWidgetState.STATE_DISCONNECTED, ""
                    )
                    // Do not leave the foreground service + connecting
                    // notification behind (wave 2.8.0).
                    stopForeground(STOP_FOREGROUND_REMOVE)
                    stopSelf()
                    return@Thread
                }
                val error = status.optString("error").ifBlank {
                    status.optString("error_message_fa")
                }
                if (error.isNotBlank()) {
                    throw IllegalStateException(error)
                }
                if (status.optString("state") != "connected") {
                    throw IllegalStateException("هسته به وضعیت متصل نرسید.")
                }

                synchronized(stateLock) {
                    if (!isCurrent(generation)) {
                        closeTun(tun)
                        return@Thread
                    }
                    isRunning = true
                }
                lastError = null
                MlzWidgetState.storeLastError(this, null)
                val nodeName = status.optString("active_node_name")
                MlzWidgetState.publish(
                    this, MlzWidgetState.STATE_CONNECTED, nodeName
                )
                updateNotification(
                    MlzWidgetState.notificationTextFA(
                        MlzWidgetState.STATE_CONNECTED, nodeName
                    )
                )
                startNetworkMonitor()
            } catch (e: Throwable) {
                // Only the current generation may fail the tunnel
                // closed; a stale thread's failure must not tear
                // down the attempt that replaced it.
                if (isCurrent(generation)) {
                    failClosed(
                        e.message ?: "راه‌اندازی هسته اندروید ناموفق بود.",
                        generation
                    )
                }
            } finally {
                // isStarting belongs to the active generation only.
                synchronized(stateLock) {
                    if (isCurrent(generation)) {
                        isStarting = false
                    }
                }
            }
        }.start()
    }

    private fun failClosed(message: String, generation: Int? = null) {
        synchronized(stateLock) {
            if (generation != null && !isCurrent(generation)) return
            // Invalidate any in-flight start thread of this attempt.
            activeGeneration.incrementAndGet()
            isRunning = false
            isStarting = false
        }
        stopNetworkMonitor()
        recordError(message)
        // Keep the stored server name: the error surface shows which
        // server failed, the status line says it is not connected.
        MlzWidgetState.publish(this, MlzWidgetState.STATE_ERROR)
        // Wave 2.7.0: a torn-down core must not stay "initialized".
        MlzCoreBridge.resetInitialized()
        try {
            MlzCoreBridge.disconnect()
        } catch (_: Throwable) {
        }
        closeTun(detachTun())
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            @Suppress("DEPRECATION")
            stopForeground(true)
        }
        stopSelf()
    }

    /** Detaches the shared TUN reference; the caller closes it. */
    private fun detachTun(): ParcelFileDescriptor? =
        synchronized(tunLock) {
            val tun = tunInterface
            tunInterface = null
            tun
        }

    /**
     * Closes [expected] only — never whatever TUN a newer attempt
     * has since installed as the shared reference.
     */
    private fun closeTun(expected: ParcelFileDescriptor?) {
        if (expected == null) return
        synchronized(tunLock) {
            if (tunInterface === expected) {
                tunInterface = null
            }
        }
        try {
            expected.close()
        } catch (_: Throwable) {
        }
    }

    private fun stopTunnel() {
        // Invalidate the in-flight start generation first, so its
        // thread can no longer publish, fail-close or clear flags
        // belonging to a later attempt.
        synchronized(stateLock) {
            activeGeneration.incrementAndGet()
            isRunning = false
            isStarting = false
        }
        stopRequested = true
        stopNetworkMonitor()
        // An explicit stop is not a failure: clear any recorded
        // reason (e.g. a rejected second start) so it cannot
        // resurface as a stale error on the next status read.
        lastError = null
        MlzWidgetState.storeLastError(this, null)
        // Wave 2.7.0: reset synchronously, before a new start can
        // run, so status never trusts the tearing-down core.
        MlzCoreBridge.resetInitialized()
        MlzWidgetState.publish(this, MlzWidgetState.STATE_DISCONNECTED, "")
        // Detach now so a fresh start builds its own TUN instead of
        // reusing the descriptor this stop is about to close.
        val tunToClose = detachTun()
        // Go's Disconnect may wait on the core runner's lock while a start is
        // in progress; keep that off the main thread to avoid an ANR. The TUN
        // is closed after the cores stop so no packet escapes in between.
        Thread {
            try {
                MlzCoreBridge.disconnect()
            } catch (_: Throwable) {
            }
            closeTun(tunToClose)
        }.start()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            @Suppress("DEPRECATION")
            stopForeground(true)
        }
        stopSelf()
    }

    /**
     * Forwards screen on/off and battery-saver changes to the engine so the
     * 10-second connected-server health check backs off while the screen is
     * off or battery saver is on.
     */
    private fun startPowerMonitor() {
        if (powerReceiver != null) return
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                pushPowerState()
            }
        }
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_SCREEN_OFF)
            addAction(PowerManager.ACTION_POWER_SAVE_MODE_CHANGED)
        }
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
            } else {
                registerReceiver(receiver, filter)
            }
            powerReceiver = receiver
        } catch (_: Throwable) {
            powerReceiver = null
        }
        pushPowerState()
    }

    private fun pushPowerState() {
        try {
            val pm = getSystemService(PowerManager::class.java)
            MlzCoreBridge.setPowerState(pm.isInteractive, pm.isPowerSaveMode)
        } catch (_: Throwable) {
        }
    }

    private fun stopPowerMonitor() {
        val receiver = powerReceiver ?: return
        powerReceiver = null
        try {
            unregisterReceiver(receiver)
        } catch (_: Throwable) {
        }
    }

    private fun startNetworkMonitor() {
        startPowerMonitor()
        if (networkCallback != null) return
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                MlzCoreBridge.updateNetwork(this@MlzVpnService)
            }

            override fun onLost(network: Network) {
                MlzCoreBridge.updateNetwork(this@MlzVpnService)
            }

            override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) {
                MlzCoreBridge.updateNetwork(this@MlzVpnService)
            }
        }
        try {
            val request = NetworkRequest.Builder()
                .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .build()
            getSystemService(ConnectivityManager::class.java)
                .registerNetworkCallback(request, callback)
            networkCallback = callback
        } catch (_: Throwable) {
            networkCallback = null
        }
    }

    private fun stopNetworkMonitor() {
        stopPowerMonitor()
        val callback = networkCallback ?: return
        networkCallback = null
        try {
            getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(callback)
        } catch (_: Throwable) {
        }
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val mgr = getSystemService(NotificationManager::class.java)
            val ch = NotificationChannel(
                CHANNEL_ID,
                "MLZ VPN Tunnel",
                NotificationManager.IMPORTANCE_LOW
            )
            mgr.createNotificationChannel(ch)
        }
    }

    private fun updateNotification(text: String) {
        val mgr = getSystemService(NotificationManager::class.java)
        mgr.notify(NOTIF_ID, buildNotification(text))
    }

    private fun buildNotification(text: String): Notification =
        MlzWidgetState.buildNotification(this, text)

    override fun onRevoke() {
        stopTunnel()
        super.onRevoke()
    }

    override fun onDestroy() {
        stopNetworkMonitor()
        // Even a service destroyed mid-start must tear down the Go dataplane, or
        // the next Connect could reuse a half-initialized orchestrator.
        if (isRunning || isStarting) {
            stopTunnel()
        } else {
            // Wave 2.3.0: destroyed with a stale busy/connected stored
            // state (system kill, force-stop of the service) must not
            // leave the widget/tile claiming a tunnel. A stored error
            // stays: it is the honest last outcome.
            val stored = MlzWidgetState.storedState(this)
            if (stored == MlzWidgetState.STATE_CONNECTED ||
                stored == MlzWidgetState.STATE_CONNECTING ||
                stored == MlzWidgetState.STATE_HEALING
            ) {
                MlzWidgetState.publish(
                    this, MlzWidgetState.STATE_DISCONNECTED, ""
                )
            }
        }
        super.onDestroy()
    }
}
