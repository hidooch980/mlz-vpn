package com.mlzvpn.app

import android.content.Context

/**
 * Native store for wave 1.1.0 auto-connect settings. The BootReceiver and
 * the VPN service run before/without Flutter, so they read these values
 * directly; Flutter pushes changes through the method channel.
 *
 * Defaults are the safe ones: auto-connect on boot OFF (explicit opt-in),
 * auto-reconnect after a network change ON (it only acts while connected).
 */
object MlzAutoConnect {
    private const val PREFS = "mlz_auto_connect"
    private const val KEY_BOOT = "auto_connect_boot"
    private const val KEY_RECONNECT = "auto_reconnect_network"
    private const val KEY_ENGINE_MODE = "last_engine_mode"
    private const val KEY_COUNTRY = "last_country_code"
    private const val KEY_BATTERY = "last_battery_saver"

    private fun prefs(context: Context) =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    fun bootEnabled(context: Context): Boolean =
        prefs(context).getBoolean(KEY_BOOT, false)

    fun reconnectEnabled(context: Context): Boolean =
        prefs(context).getBoolean(KEY_RECONNECT, true)

    fun setBootEnabled(context: Context, enabled: Boolean) {
        prefs(context).edit().putBoolean(KEY_BOOT, enabled).apply()
    }

    fun setReconnectEnabled(context: Context, enabled: Boolean) {
        prefs(context).edit().putBoolean(KEY_RECONNECT, enabled).apply()
    }

    /** Remembers the last user-chosen connection parameters for boot start. */
    fun rememberConnect(context: Context, engineMode: String, countryCode: String, batterySaver: Boolean) {
        prefs(context).edit()
            .putString(KEY_ENGINE_MODE, engineMode)
            .putString(KEY_COUNTRY, countryCode)
            .putBoolean(KEY_BATTERY, batterySaver)
            .apply()
    }

    fun lastEngineMode(context: Context): String =
        prefs(context).getString(KEY_ENGINE_MODE, "auto") ?: "auto"

    fun lastCountryCode(context: Context): String =
        prefs(context).getString(KEY_COUNTRY, "auto") ?: "auto"

    fun lastBatterySaver(context: Context): Boolean =
        prefs(context).getBoolean(KEY_BATTERY, true)
}
