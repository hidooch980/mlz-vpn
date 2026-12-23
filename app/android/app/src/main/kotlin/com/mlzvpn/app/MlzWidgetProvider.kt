package com.mlzvpn.app

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.widget.RemoteViews

/**
 * Wave 1.3.0 home-screen widget: live connection status and one-tap
 * connect/disconnect. The tap mirrors the Quick Settings tile: running
 * or starting cancels; disconnected connects directly when VPN
 * permission already exists, otherwise opens the app for the system
 * permission prompt. It never claims a tunnel that is not confirmed.
 */
class MlzWidgetProvider : AppWidgetProvider() {

    companion object {
        const val ACTION_TOGGLE = "com.mlzvpn.app.WIDGET_TOGGLE"
        private const val EXTRA_TOKEN = "widget_token"

        // The receiver must stay exported for APPWIDGET_UPDATE, so the
        // toggle action carries a per-install random token only our own
        // PendingIntent knows; other apps cannot forge it (wave 2.8.0).
        fun token(context: Context): String {
            val prefs = context.getSharedPreferences("mlz_widget", Context.MODE_PRIVATE)
            var t = prefs.getString(EXTRA_TOKEN, null)
            if (t.isNullOrEmpty()) {
                t = java.util.UUID.randomUUID().toString()
                prefs.edit().putString(EXTRA_TOKEN, t).apply()
            }
            return t
        }
    }

    override fun onUpdate(
        context: Context,
        appWidgetManager: AppWidgetManager,
        appWidgetIds: IntArray
    ) {
        for (id in appWidgetIds) {
            appWidgetManager.updateAppWidget(id, buildViews(context))
        }
    }

    override fun onReceive(context: Context, intent: Intent) {
        super.onReceive(context, intent)
        if (intent.action == ACTION_TOGGLE &&
            intent.getStringExtra(EXTRA_TOKEN) == token(context)
        ) {
            toggle(context)
            val manager = AppWidgetManager.getInstance(context)
            val ids = manager.getAppWidgetIds(
                android.content.ComponentName(context, MlzWidgetProvider::class.java)
            )
            onUpdate(context, manager, ids)
        }
    }

    private fun buildViews(context: Context): RemoteViews {
        val state = MlzWidgetState.currentState(context)
        val views = RemoteViews(context.packageName, R.layout.mlz_widget)
        views.setTextViewText(R.id.mlz_widget_status, MlzWidgetState.statusLabelFA(state))
        views.setTextViewText(R.id.mlz_widget_action, MlzWidgetState.actionLabelFA(state))
        views.setTextViewText(
            R.id.mlz_widget_node,
            MlzWidgetState.nodeLabelFA(state, MlzWidgetState.nodeName(context))
        )
        val toggleIntent = Intent(context, MlzWidgetProvider::class.java).apply {
            action = ACTION_TOGGLE
            putExtra(EXTRA_TOKEN, token(context))
        }
        val pending = PendingIntent.getBroadcast(
            context, 0, toggleIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        views.setOnClickPendingIntent(R.id.mlz_widget_root, pending)
        views.setOnClickPendingIntent(R.id.mlz_widget_action, pending)
        return views
    }

    private fun toggle(context: Context) {
        if (MlzVpnService.isRunning || MlzVpnService.isStarting) {
            val stop = Intent(context, MlzVpnService::class.java).apply {
                action = MlzVpnService.ACTION_STOP
            }
            try { context.startService(stop) } catch (_: Exception) { return }
            MlzWidgetState.publish(
                context, MlzWidgetState.STATE_DISCONNECTED, ""
            )
            return
        }
        if (VpnService.prepare(context) != null) {
            // Permission prompt needs an Activity.
            val open = Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(open)
            return
        }
        val start = Intent(context, MlzVpnService::class.java).apply {
            action = MlzVpnService.ACTION_START
            putExtra("engine_mode", MlzAutoConnect.lastEngineMode(context))
            putExtra("country_code", MlzAutoConnect.lastCountryCode(context))
            putExtra("battery_saver", MlzAutoConnect.lastBatterySaver(context))
        }
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(start)
            } else {
                context.startService(start)
            }
        } catch (_: Exception) {
            MlzWidgetState.publish(context, MlzWidgetState.STATE_ERROR, "")
            return
        }
        // Fresh attempt: clear the previous server name so the widget
        // never implies it is reconnecting to that server.
        MlzWidgetState.publish(context, MlzWidgetState.STATE_CONNECTING, "")
    }
}
