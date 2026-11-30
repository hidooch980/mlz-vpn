package com.mlzvpn.app

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService

/**
 * Android Quick Settings tile allowing one-tap toggle directly from the notification shade.
 */
class MlzTileService : TileService() {

    override fun onStartListening() {
        super.onStartListening()
        qsTile?.apply {
            state = if (MlzVpnService.isRunning || MlzVpnService.isStarting) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
            label = "MLZ VPN"
            updateTile()
        }
    }

    override fun onClick() {
        super.onClick()
        // A tap while connecting cancels, like the in-app button; before, it
        // sent a second start that the service silently ignored.
        if (MlzVpnService.isRunning || MlzVpnService.isStarting) {
            val stop = Intent(this, MlzVpnService::class.java).apply { action = MlzVpnService.ACTION_STOP }
            startService(stop)
            qsTile?.state = Tile.STATE_INACTIVE
            qsTile?.updateTile()
            return
        }

        if (VpnService.prepare(this) != null) {
            openApp()
            return
        }

        val start = Intent(this, MlzVpnService::class.java).apply {
            action = MlzVpnService.ACTION_START
            putExtra("engine_mode", "auto")
            putExtra("country_code", "auto")
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(start)
        } else {
            startService(start)
        }
        // Do not claim an active tunnel here: MlzVpnService fails closed if the
        // native core is missing, and onStartListening will reflect the truth.
        qsTile?.state = Tile.STATE_INACTIVE
        qsTile?.updateTile()
    }

    /**
     * Android 14 (API 34) throws UnsupportedOperationException for the Intent
     * overload of startActivityAndCollapse when the app targets API 34+, so the
     * tile crashed instead of opening the VPN permission prompt.
     */
    @SuppressLint("StartActivityAndCollapseDeprecated")
    private fun openApp() {
        val intent = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) {
            val pending = PendingIntent.getActivity(
                this, 0, intent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            startActivityAndCollapse(pending)
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }
}
