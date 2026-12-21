package com.mlzvpn.app

import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.service.quicksettings.TileService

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

    const val STATE_CONNECTED = "connected"
    const val STATE_CONNECTING = "connecting"
    const val STATE_HEALING = "healing"
    const val STATE_ERROR = "error"
    const val STATE_DISCONNECTED = "disconnected"

    private fun prefs(context: Context) =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun currentState(context: Context): String {
        // The live service flags win over the stored value so a killed
        // process never leaves a stale "connected" on the widget.
        if (MlzVpnService.isRunning) return STATE_CONNECTED
        if (MlzVpnService.isStarting) return STATE_CONNECTING
        val stored = prefs(context).getString(KEY_STATE, STATE_DISCONNECTED)
        return if (stored == STATE_CONNECTED || stored == STATE_CONNECTING ||
            stored == STATE_HEALING
        ) {
            STATE_DISCONNECTED
        } else {
            stored ?: STATE_DISCONNECTED
        }
    }

    fun nodeName(context: Context): String =
        prefs(context).getString(KEY_NODE, "") ?: ""

    /** Records a state change and refreshes tile + widget surfaces. */
    fun publish(context: Context, state: String, nodeName: String = "") {
        prefs(context).edit()
            .putString(KEY_STATE, state)
            .putString(KEY_NODE, nodeName)
            .apply()
        refreshSurfaces(context)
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
        return if (state == STATE_CONNECTED && nodeName.isNotBlank()) {
            "$base • $nodeName"
        } else {
            base
        }
    }

    fun isActive(state: String): Boolean = state == STATE_CONNECTED
    fun isBusy(state: String): Boolean =
        state == STATE_CONNECTING || state == STATE_HEALING
}
