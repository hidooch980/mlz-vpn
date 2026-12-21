package com.mlzvpn.app

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import androidx.core.app.NotificationCompat

/**
 * Wave 1.1.0 auto-connect on boot. Runs after reboot (and after an app
 * update) only when the user opted in. If the VPN permission was already
 * granted, the tunnel starts directly with the last chosen parameters; if
 * not, Android forbids showing the permission dialog from the background,
 * so the user gets a notification that opens the app instead. Nothing here
 * connects when the setting is off (the default).
 */
class MlzBootReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED,
            Intent.ACTION_MY_PACKAGE_REPLACED,
            "android.intent.action.QUICKBOOT_POWERON" -> Unit
            else -> return
        }
        if (!MlzAutoConnect.bootEnabled(context)) return
        if (MlzVpnService.isRunning || MlzVpnService.isStarting) return
        if (!MlzCoreBridge.available()) return

        if (VpnService.prepare(context) != null) {
            // Permission not granted yet (or revoked): ask via notification.
            notifyOpenApp(context)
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
        } catch (_: Throwable) {
            // Background-start restrictions on some OEM builds: fall back to
            // the notification instead of failing silently.
            notifyOpenApp(context)
        }
    }

    private fun notifyOpenApp(context: Context) {
        try {
            val mgr = context.getSystemService(NotificationManager::class.java)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                mgr.createNotificationChannel(
                    NotificationChannel(
                        CHANNEL_ID, "اتصال خودکار MLZ VPN",
                        NotificationManager.IMPORTANCE_DEFAULT
                    )
                )
            }
            val open = PendingIntent.getActivity(
                context, 0,
                Intent(context, MainActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            val notification = NotificationCompat.Builder(context, CHANNEL_ID)
                .setSmallIcon(android.R.drawable.ic_lock_lock)
                .setContentTitle("MLZ VPN")
                .setContentText("برای اتصال خودکار، برنامه را باز کنید و مجوز VPN را تأیید کنید.")
                .setContentIntent(open)
                .setAutoCancel(true)
                .build()
            mgr.notify(NOTIF_ID, notification)
        } catch (_: Throwable) {
        }
    }

    companion object {
        private const val CHANNEL_ID = "mlz_auto_connect"
        private const val NOTIF_ID = 1002
    }
}
