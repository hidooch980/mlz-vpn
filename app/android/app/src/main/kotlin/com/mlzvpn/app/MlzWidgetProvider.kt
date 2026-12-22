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
        if (intent.action == ACTION_TOGGLE) {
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
            context.startService(stop)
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
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            context.startForegroundService(start)
        } else {
            context.startService(start)
        }
        // Fresh attempt: clear the previous server name so the widget
        // never implies it is reconnecting to that server.
        MlzWidgetState.publish(context, MlzWidgetState.STATE_CONNECTING, "")
    }
}
