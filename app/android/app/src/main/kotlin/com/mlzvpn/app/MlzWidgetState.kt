package com.mlzvpn.app

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.service.quicksettings.TileService
import androidx.core.app.NotificationCompat

/**
 * Wave 1.3.0 shared connection state for the Quick Settings tile, home
 * widget and persistent notification. Labels mirror the tested Dart
 * logic in lib/services/widget_state.dart exactly.
 *
 * Honesty rule: only a confirmed connected tunnel is "active"; a
 * connecting tunnel is never shown as protected.
 */
object MlzWidgetState {
    private const val PREFS = "mlz_widget_state"
    private const val KEY_STATE = "state"
    private const val KEY_NODE = "node_name"
    private const val KEY_LAST_ERROR = "last_error_fa"

    const val STATE_CONNECTED = "connected"
    const val STATE_CONNECTING = "connecting"
    const val STATE_HEALING = "healing"
    const val STATE_ERROR = "error"
    const val STATE_DISCONNECTED = "disconnected"

    private fun prefs(context: Context) =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    /** Raw stored value, before live-flag resolution. */
    fun storedState(context: Context): String =
        prefs(context).getString(KEY_STATE, STATE_DISCONNECTED)
            ?: STATE_DISCONNECTED

    /**
     * Wave 2.3.0 resolution, mirroring resolveWidgetState in Dart:
     * - starting service: connecting, whatever was stored;
     * - running service: trust the stored state — the engine can be
     *   healing/failed/gone while the VpnService is still up, and
     *   "connected and safe" then would be a lie (only the brief
     *   stored-connecting race before the connected publish resolves
     *   to connected, since isRunning is set after core confirmation);
     * - no live service (kill/reboot/force-stop): a stored
     *   connected/connecting/healing is stale -> disconnected, while a
     *   stored error stays visible until the next attempt.
     */
    fun currentState(context: Context): String {
        if (MlzVpnService.isStarting) return STATE_CONNECTING
        val stored = storedState(context)
        if (MlzVpnService.isRunning) {
            return if (stored == STATE_CONNECTING) STATE_CONNECTED else stored
        }
        return if (stored == STATE_CONNECTED || stored == STATE_CONNECTING ||
            stored == STATE_HEALING
        ) {
            STATE_DISCONNECTED
        } else {
            stored
        }
    }

    fun isValidState(state: String): Boolean = state == STATE_CONNECTED ||
        state == STATE_CONNECTING || state == STATE_HEALING ||
        state == STATE_ERROR || state == STATE_DISCONNECTED

    fun nodeName(context: Context): String =
        prefs(context).getString(KEY_NODE, "") ?: ""

    /**
     * Wave 2.5.0: the last connect failure, persisted so it survives
     * process death. Before this, lastError lived only in a companion
     * var: if Android killed the process after a failed start, the
     * reopened app showed plain "disconnected" with no reason.
     * Passing null/blank clears it (new attempt / success / disconnect).
     */
    fun storeLastError(context: Context, message: String?) {
        val editor = prefs(context).edit()
        if (message.isNullOrBlank()) {
            editor.remove(KEY_LAST_ERROR)
        } else {
            editor.putString(KEY_LAST_ERROR, message)
        }
        editor.apply()
    }

    fun lastError(context: Context): String? =
        prefs(context).getString(KEY_LAST_ERROR, null)?.takeIf { it.isNotBlank() }

    /**
     * Records a state change and refreshes tile + widget surfaces.
     * [nodeName] null keeps the stored server name (healing/error keep
     * showing which server was active), "" clears it (disconnect and
     * a fresh connect attempt), a value replaces it.
     */
    fun publish(context: Context, state: String, nodeName: String? = null) {
        if (!isValidState(state)) return
        val editor = prefs(context).edit().putString(KEY_STATE, state)
        if (nodeName != null) editor.putString(KEY_NODE, nodeName)
        editor.apply()
        refreshSurfaces(context)
        // Wave 2.3.0: keep the persistent notification honest too —
        // healing/error transitions published by the app must not leave
        // a stale "connected and safe" notification behind.
        if (MlzVpnService.isRunning) {
            try {
                val mgr = context.getSystemService(NotificationManager::class.java)
                mgr.notify(
                    MlzVpnService.NOTIF_ID,
                    buildNotification(
                        context,
                        notificationTextFA(state, nodeName(context))
                    )
                )
            } catch (_: Throwable) {
            }
        }
    }

    /** Shared tunnel notification (service + state publisher). */
    fun buildNotification(context: Context, text: String): Notification {
        val stopIntent = Intent(context, MlzVpnService::class.java).apply {
            action = MlzVpnService.ACTION_STOP
        }
        val stopPending = PendingIntent.getService(
            context, 0, stopIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val openIntent = Intent(context, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        }
        val openPending = PendingIntent.getActivity(
            context, 1, openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        return NotificationCompat.Builder(context, MlzVpnService.CHANNEL_ID)
            .setContentTitle("MLZ VPN")
            .setContentText(text)
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentIntent(openPending)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .addAction(
                android.R.drawable.ic_menu_close_clear_cancel,
                "قطع اتصال",
                stopPending
            )
            .build()
    }

    fun refreshSurfaces(context: Context) {
        try {
            val manager = AppWidgetManager.getInstance(context)
            val ids = manager.getAppWidgetIds(
                ComponentName(context, MlzWidgetProvider::class.java)
            )
            if (ids.isNotEmpty()) {
                val intent = Intent(context, MlzWidgetProvider::class.java).apply {
                    action = AppWidgetManager.ACTION_APPWIDGET_UPDATE
                    putExtra(AppWidgetManager.EXTRA_APPWIDGET_IDS, ids)
                }
                context.sendBroadcast(intent)
            }
        } catch (_: Throwable) {
        }
        try {
            TileService.requestListeningState(
                context,
                ComponentName(context, MlzTileService::class.java)
            )
        } catch (_: Throwable) {
        }
    }

    /** Tile subtitle / widget status line. Mirrors widgetStatusLabelFA. */
    fun statusLabelFA(state: String): String = when (state) {
        STATE_CONNECTED -> "متصل و امن است"
        STATE_CONNECTING -> "در حال اتصال…"
        STATE_HEALING -> "در حال ترمیم اتصال…"
        STATE_ERROR -> "اتصال ناموفق بود"
        else -> "قطع است — برای اتصال ضربه بزنید"
    }

    /** One-tap action label. Mirrors widgetActionLabelFA. */
    fun actionLabelFA(state: String): String = when (state) {
        STATE_CONNECTED, STATE_CONNECTING, STATE_HEALING -> "قطع اتصال"
        else -> "اتصال"
    }

    /** Persistent notification text. Mirrors notificationTextFA. */
    fun notificationTextFA(state: String, nodeName: String = ""): String {
        val base = when (state) {
            STATE_CONNECTED -> "MLZ VPN متصل و امن است"
            STATE_CONNECTING -> "در حال آماده‌سازی هسته..."
            STATE_HEALING -> "در حال ترمیم خودکار اتصال..."
            STATE_ERROR -> "اتصال برقرار نشد"
            else -> "MLZ VPN قطع است"
        }
        return if ((state == STATE_CONNECTED || state == STATE_HEALING) &&
            nodeName.isNotBlank()
        ) {
            "$base • $nodeName"
        } else {
            base
        }
    }

    /**
     * Server-name line on the widget. Mirrors widgetNodeLabelFA: the
     * active server stays while connected/healing; disconnected/error
     * must not imply a live server.
     */
    fun nodeLabelFA(state: String, nodeName: String): String =
        if ((state == STATE_CONNECTED || state == STATE_HEALING) &&
            nodeName.isNotBlank()
        ) {
            nodeName
        } else {
            "MLZ VPN"
        }

    fun isActive(state: String): Boolean = state == STATE_CONNECTED
    fun isBusy(state: String): Boolean =
        state == STATE_CONNECTING || state == STATE_HEALING
}
