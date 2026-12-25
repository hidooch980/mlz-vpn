package com.mlzvpn.app

import android.content.Context
import android.net.VpnService
import org.json.JSONArray
import org.json.JSONObject

/**
 * Wave 1.3.0 per-app split tunneling on Android. The choice is stored
 * natively (the VpnService runs without Flutter) and enforced twice:
 * here through VpnService.Builder allowed/disallowed applications, and
 * in the Go core through sing-box package_name route rules.
 *
 * Safe default: off — every app uses the tunnel. "only" with an empty
 * selection is inert and never disables the tunnel.
 */
object MlzSplitTunnel {
    private const val PREFS = "mlz_split_tunnel"
    private const val KEY_JSON = "split_tunnel_json"

    const val MODE_OFF = "off"
    const val MODE_BYPASS = "bypass"
    const val MODE_ONLY = "only"

    private fun prefs(context: Context) =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    /** Stores the Flutter-provided {"mode":…,"apps":[…]} choice. */
    fun store(context: Context, json: String) {
        prefs(context).edit().putString(KEY_JSON, json).apply()
    }

    fun storedJson(context: Context): String =
        prefs(context).getString(KEY_JSON, """{"mode":"off","apps":[]}""")
            ?: """{"mode":"off","apps":[]}"""

    fun mode(context: Context): String = try {
        JSONObject(storedJson(context)).optString("mode", MODE_OFF)
    } catch (_: Throwable) {
        MODE_OFF
    }

    fun apps(context: Context): List<String> = try {
        val arr: JSONArray =
            JSONObject(storedJson(context)).optJSONArray("apps") ?: JSONArray()
        (0 until arr.length()).mapNotNull { i ->
            arr.optString(i).trim().takeIf { it.isNotEmpty() }
        }
    } catch (_: Throwable) {
        emptyList()
    }

    fun isActive(context: Context): Boolean {
        val m = mode(context)
        return (m == MODE_BYPASS || m == MODE_ONLY) && apps(context).isNotEmpty()
    }

    /**
     * Applies the choice to the TUN builder. Our own package is always
     * disallowed (the core's sockets must not loop into the TUN); in
     * only-mode the selected packages are the allowed set, in
     * bypass-mode they join the disallowed set. Unknown packages are
     * skipped by Android with NameNotFoundException — caught per app so
     * one uninstalled app cannot break the whole tunnel.
     */
    fun applyToBuilder(context: Context, builder: VpnService.Builder) {
        val own = context.packageName
        val selected = apps(context).filter { it != own }
        when (mode(context)) {
            MODE_ONLY -> {
                if (selected.isEmpty()) {
                    disallowOwnOrThrow(context, builder)
                    return
                }
                var allowed = 0
                for (pkg in selected) {
                    try {
                        builder.addAllowedApplication(pkg)
                        allowed++
                    } catch (_: Throwable) {
                    }
                }
                if (allowed == 0) {
                    // Empty allowed set means NO restriction in Android:
                    // every app (including SHAH itself) would enter the
                    // TUN. Fail closed instead (wave 2.8.0).
                    throw IllegalStateException(
                        "هیچ‌کدام از برنامه‌های انتخاب‌شده برای تونل یافت نشد"
                    )
                }
                // Note: with an allowed set, our own package is already
                // outside the tunnel; addDisallowedApplication must not
                // be mixed with addAllowedApplication.
            }
            MODE_BYPASS -> {
                disallowOwnOrThrow(context, builder)
                for (pkg in selected) disallow(builder, pkg)
            }
            else -> disallowOwnOrThrow(context, builder)
        }
    }

    private fun disallow(builder: VpnService.Builder, pkg: String) {
        try {
            builder.addDisallowedApplication(pkg)
        } catch (_: Throwable) {
        }
    }

    /**
     * Wave 2.5.0 fail-closed: if our own package cannot be disallowed,
     * the core's sockets would loop into the TUN and blackhole. That
     * must abort the start with a Persian error, never proceed silently.
     */
    private fun disallowOwnOrThrow(context: Context, builder: VpnService.Builder) {
        try {
            builder.addDisallowedApplication(context.packageName)
        } catch (e: Throwable) {
            throw IllegalStateException(
                "حذف خود برنامه از تونل ناموفق بود؛ برای جلوگیری از حلقهٔ ترافیک اتصال انجام نشد.",
                e
            )
        }
    }
}
