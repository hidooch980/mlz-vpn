package com.mlzvpn.app

import android.Manifest
import android.app.Activity
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.WindowManager
import android.widget.Toast
import androidx.core.app.NotificationCompat
import androidx.core.content.FileProvider
import io.flutter.embedding.android.FlutterFragmentActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import org.json.JSONObject
import java.io.File
import java.util.concurrent.Executors

class MainActivity : FlutterFragmentActivity() {
    companion object {
        private const val CHANNEL = "com.mlzvpn.app/engine"
        private const val REQ_VPN_PERMISSION = 4001
        private const val REQ_NOTIFICATION_PERMISSION = 4002
        private const val UPDATE_CHANNEL = "mlz_app_updates"
        private const val UPDATE_NOTIFICATION_ID = 4100
    }

    private val engineExecutor = Executors.newCachedThreadPool()
    private val mainHandler = Handler(Looper.getMainLooper())
    private var pendingConnectArgs: Map<String, Any?>? = null
    private var pendingResult: MethodChannel.Result? = null
    private var pendingInstallPath: String? = null
    private var awaitingInstallPermission = false

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        requestNotificationPermission()

        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "connect" -> handleConnect(call.arguments as? Map<String, Any?> ?: emptyMap(), result)
                "disconnect" -> {
                    val stopIntent = Intent(this, MlzVpnService::class.java).apply {
                        action = MlzVpnService.ACTION_STOP
                    }
                    startService(stopIntent)
                    // Also publish directly: if the service was already
                    // dead its stop path may never run, and the widget
                    // must not keep a stale connected/error state.
                    MlzWidgetState.publish(
                        this, MlzWidgetState.STATE_DISCONNECTED, ""
                    )
                    MlzWidgetState.storeLastError(this, null)
                    MlzVpnService.clearLastError()
                    result.success("""{"state":"disconnected"}""")
                }
                "getStatus" -> result.success(currentStatus())
                // Wave 2.3.0: the app forwards snapshot transitions the
                // service cannot see (healing, engine gone, server
                // change) so widget/tile/notification stay truthful.
                "publishWidgetState" -> {
                    val state = call.argument<String>("state") ?: ""
                    if (MlzWidgetState.isValidState(state)) {
                        MlzWidgetState.publish(
                            this, state, call.argument<String>("node_name")
                        )
                    }
                    result.success(true)
                }
                "health" -> jsonCall(result) {
                    if (MlzCoreBridge.available()) MlzCoreBridge.health()
                    else """{"ok":false,"code":"core_unavailable"}"""
                }
                "testIpHealth" -> jsonCall(result) { MlzCoreBridge.testIpHealth() }
                // Diagnostics can run without a live VPN: the Go bridge falls
                // back to local network/DNS probes when the tunnel is stopped.
                "runDiagnostics" -> jsonCall(result) { MlzCoreBridge.runDiagnostics() }
                // Wave 2.2.0: speed is measured through the tunnel, so the
                // core must be up; without it this fails closed instead of
                // measuring the direct line.
                "runSpeedTest" -> jsonCall(result) { requireCore(); MlzCoreBridge.runSpeedTest() }
                // Wave 2.4.0: anonymous mode, DNS/IP leak check and
                // kill-switch self-test. Deliberately NOT requireCore():
                // the setting must be changeable while disconnected and
                // the checks answer honestly (connected=false /
                // supported=false) without a live tunnel. A missing AAR
                // still fails closed with a Persian error via jsonCall.
                "setAnonymousMode" -> {
                    val enabled = call.argument<Boolean>("enabled") ?: false
                    jsonCall(result) { MlzCoreBridge.setAnonymousMode(enabled) }
                }
                "leakCheck" -> jsonCall(result) { MlzCoreBridge.leakCheck() }
                "killSwitchSelfTest" -> jsonCall(result) { MlzCoreBridge.killSwitchSelfTest() }
                // Wave 2.4.0 invite-a-friend: native share sheet, no new
                // dependency. Falls back to copy on the Dart side when
                // no activity can handle the intent.
                "shareText" -> {
                    val text = call.argument<String>("text") ?: ""
                    if (text.isBlank()) {
                        result.success(false)
                    } else {
                        try {
                            val send = Intent(Intent.ACTION_SEND).apply {
                                type = "text/plain"
                                putExtra(Intent.EXTRA_TEXT, text)
                            }
                            startActivity(Intent.createChooser(send, "معرفی MLZ VPN به دوست"))
                            result.success(true)
                        } catch (e: Throwable) {
                            result.success(false)
                        }
                    }
                }
                "autoHealDiagnostics" -> jsonCall(result) { requireCore(); MlzCoreBridge.autoHealDiagnostics() }
                "toggleLan" -> {
                    val enabled = call.argument<Boolean>("enabled") ?: false
                    val usePin = call.argument<Boolean>("use_pin") ?: false
                    jsonCall(result) { requireCore(); MlzCoreBridge.toggleLan(enabled, usePin) }
                }
                "checkUpdate" -> jsonCall(result) {
                    if (MlzCoreBridge.available() && MlzCoreBridge.initialized) {
                        MlzCoreBridge.checkUpdate()
                    } else {
                        MlzCoreBridge.checkUpdateStandalone(this)
                    }
                }
                "setSecureFlag" -> {
                    val secure = (call.argument<Boolean>("secure")) ?: false
                    if (secure) {
                        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
                    } else {
                        window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
                    }
                    result.success(true)
                }
                "installApk" -> {
                    val apkPath = call.argument<String>("path")
                    if (apkPath.isNullOrBlank()) {
                        result.error("INVALID_PATH", "مسیر فایل به‌روزرسانی خالی است.", null)
                    } else {
                        result.success(triggerApkInstall(File(apkPath)))
                    }
                }
                "downloadUpdate" -> handleDownloadUpdate(call, result)
                "setAutoConnect" -> {
                    // Wave 1.1.0: native store read by BootReceiver/service.
                    call.argument<Boolean>("boot")?.let {
                        MlzAutoConnect.setBootEnabled(this, it)
                    }
                    call.argument<Boolean>("reconnect")?.let {
                        MlzAutoConnect.setReconnectEnabled(this, it)
                        MlzCoreBridge.setAutoReconnect(it)
                    }
                    result.success(true)
                }
                // ── Wave 1.3.0 user features ──────────────────────────
                "setSplitTunnel" -> {
                    val split = call.argument<Map<String, Any?>>("split_tunnel")
                        ?: emptyMap()
                    val json = JSONObject()
                    json.put("mode", (split["mode"] as? String) ?: "off")
                    val apps = org.json.JSONArray()
                    (split["apps"] as? List<*>)?.forEach { apps.put(it.toString()) }
                    json.put("apps", apps)
                    // Stored natively for VpnService.Builder; the Go core
                    // validates and persists the same choice.
                    MlzSplitTunnel.store(this, json.toString())
                    jsonCall(result) {
                        if (MlzCoreBridge.available()) {
                            MlzCoreBridge.setSplitTunnel(
                                cacheDir.absolutePath, json.toString()
                            )
                        } else {
                            "{\"ok\":true}"
                        }
                    }
                }
                "listPersonalServers" -> jsonCall(result) {
                    MlzCoreBridge.personalServers(cacheDir.absolutePath)
                }
                "addPersonalServer" -> {
                    val req = JSONObject()
                    req.put("name", call.argument<String>("name") ?: "")
                    req.put("kind", call.argument<String>("kind") ?: "config")
                    req.put("secret", call.argument<String>("secret") ?: "")
                    jsonCall(result) {
                        MlzCoreBridge.addPersonalServer(
                            cacheDir.absolutePath, req.toString()
                        )
                    }
                }
                "updatePersonalServer" -> {
                    val req = JSONObject()
                    req.put("id", call.argument<String>("id") ?: "")
                    req.put("name", call.argument<String>("name") ?: "")
                    req.put("kind", call.argument<String>("kind") ?: "config")
                    req.put("secret", call.argument<String>("secret") ?: "")
                    jsonCall(result) {
                        MlzCoreBridge.updatePersonalServer(
                            cacheDir.absolutePath, req.toString()
                        )
                    }
                }
                "deletePersonalServer" -> {
                    val id = call.argument<String>("id") ?: ""
                    jsonCall(result) {
                        MlzCoreBridge.deletePersonalServer(cacheDir.absolutePath, id)
                    }
                }
                "testPersonalServers" -> jsonCall(result) {
                    MlzCoreBridge.testPersonalServers(cacheDir.absolutePath)
                }
                "usageSummary" -> {
                    val days = call.argument<Int>("days") ?: 7
                    jsonCall(result) {
                        MlzCoreBridge.usage(cacheDir.absolutePath, days)
                    }
                }
                // Competitor-gap wave: ad block + multihop switches.
                // Deliberately NOT requireCore(): the Go core answers
                // from the persisted files while disconnected.
                "getBlockAds" -> jsonCall(result) {
                    MlzCoreBridge.blockAds(cacheDir.absolutePath)
                }
                "setBlockAds" -> {
                    val enabled = call.argument<Boolean>("enabled") ?: true
                    jsonCall(result) {
                        MlzCoreBridge.setBlockAds(cacheDir.absolutePath, enabled)
                    }
                }
                "getMultihop" -> jsonCall(result) {
                    MlzCoreBridge.multihop(cacheDir.absolutePath)
                }
                "setMultihop" -> {
                    val enabled = call.argument<Boolean>("enabled") ?: false
                    jsonCall(result) {
                        MlzCoreBridge.setMultihop(cacheDir.absolutePath, enabled)
                    }
                }
                else -> result.notImplemented()
            }
        }
    }

    private fun requestNotificationPermission() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIFICATION_PERMISSION)
        }
    }

    private fun handleConnect(args: Map<String, Any?>, result: MethodChannel.Result) {
        // Wave 2.5.0: a second simultaneous connect is rejected with a
        // Persian error instead of racing/cancelling the running attempt
        // (or overwriting the pending permission result).
        if (MlzVpnService.isStarting || MlzVpnService.isRunning ||
            pendingResult != null
        ) {
            result.error(
                "CONNECT_IN_PROGRESS",
                "اتصال دیگری در حال انجام است؛ صبر کنید تا تمام شود یا آن را قطع کنید.",
                null
            )
            return
        }
        if (!MlzCoreBridge.available()) {
            MlzWidgetState.storeLastError(
                this,
                "هسته بومی اندروید (mlz-core.aar) در این بسته وجود ندارد؛ اتصال به‌صورت امن مسدود شد."
            )
            MlzWidgetState.publish(this, MlzWidgetState.STATE_ERROR, "")
            result.error(
                "CORE_UNAVAILABLE",
                "هسته بومی اندروید (mlz-core.aar) در این بسته وجود ندارد؛ اتصال به‌صورت امن مسدود شد.",
                null
            )
            return
        }
        val prepIntent = VpnService.prepare(this)
        if (prepIntent != null) {
            pendingConnectArgs = args
            pendingResult = result
            @Suppress("DEPRECATION")
            startActivityForResult(prepIntent, REQ_VPN_PERMISSION)
        } else {
            launchVpnService(args)
            result.success("""{"state":"connecting"}""")
        }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQ_VPN_PERMISSION) {
            val res = pendingResult
            val args = pendingConnectArgs ?: emptyMap()
            pendingResult = null
            pendingConnectArgs = null
            if (resultCode == Activity.RESULT_OK) {
                launchVpnService(args)
                res?.success("""{"state":"connecting"}""")
            } else {
                MlzWidgetState.storeLastError(
                    this, "مجوز ایجاد اتصال VPN توسط کاربر تایید نشد."
                )
                MlzWidgetState.publish(this, MlzWidgetState.STATE_ERROR, "")
                res?.error("VPN_DENIED", "مجوز ایجاد اتصال VPN توسط کاربر تایید نشد", null)
            }
        }
    }

    private fun launchVpnService(args: Map<String, Any?>) {
        MlzAutoConnect.rememberConnect(
            this,
            (args["engine_mode"] as? String) ?: "auto",
            (args["country_code"] as? String) ?: "auto",
            (args["battery_saver"] as? Boolean) ?: true
        )
        val intent = Intent(this, MlzVpnService::class.java).apply {
            action = MlzVpnService.ACTION_START
            putExtra("engine_mode", (args["engine_mode"] as? String) ?: "auto")
            putExtra("country_code", (args["country_code"] as? String) ?: "auto")
            putExtra("battery_saver", (args["battery_saver"] as? Boolean) ?: true)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
    }

    private fun requireCore() {
        if (!MlzCoreBridge.available()) {
            throw IllegalStateException("هسته بومی اندروید در این بسته موجود نیست.")
        }
        if (!MlzCoreBridge.initialized) {
            throw IllegalStateException("هسته اندروید هنوز راه‌اندازی نشده است؛ ابتدا اتصال را برقرار کنید.")
        }
    }

    private fun currentStatus(): String {
        // Wave 2.5.0: whenever the Go engine is initialized, return its
        // real snapshot — also while connecting/healing, not only after
        // isRunning. Before this the UI only ever saw a synthetic
        // "connecting"/"disconnected" during the search, so progress and
        // fallback state never reached it and a failed search looked
        // like a silent disconnect. lastError (in-memory or persisted)
        // is merged in when the snapshot carries no error of its own.
        if (MlzCoreBridge.initialized) {
            try {
                val obj = JSONObject(MlzCoreBridge.status())
                val state = obj.optString("state")
                // Wave 2.7.0: merge lastError in every state, not
                // only disconnected. A rejected second start records
                // its reason while connecting/connected, and the
                // clearing discipline (accepted start, success and
                // explicit stop all clear it) means a present
                // lastError is a real, current message — hiding it
                // during connecting made the tap look dead.
                if (obj.optString("error_message_fa").isBlank()) {
                    val err = MlzVpnService.lastError?.takeIf { it.isNotBlank() }
                        ?: MlzWidgetState.lastError(this)
                    if (!err.isNullOrBlank()) {
                        obj.put("error_message_fa", err)
                    }
                }
                // The service is the authority on "starting": if Go has
                // not flipped to connecting yet, do not report idle.
                if (MlzVpnService.isStarting && state == "disconnected") {
                    obj.put("state", "connecting")
                }
                return obj.toString()
            } catch (e: Throwable) {
                val obj = JSONObject()
                obj.put("state", "disconnected")
                obj.put(
                    "error_message_fa",
                    e.message ?: "وضعیت هسته اندروید خوانده نشد."
                )
                return obj.toString()
            }
        }
        val obj = JSONObject()
        obj.put("state", if (MlzVpnService.isStarting) "connecting" else "disconnected")
        val err = MlzVpnService.lastError?.takeIf { it.isNotBlank() }
            ?: MlzWidgetState.lastError(this)
        err?.let { obj.put("error_message_fa", it) }
        return obj.toString()
    }

    /**
     * Runs a blocking Go call off the main thread. IP tests, diagnostics and
     * auto-heal take up to minutes; running them on the platform thread froze
     * the UI and triggered "app not responding".
     */
    private fun jsonCall(result: MethodChannel.Result, block: () -> String) {
        engineExecutor.execute {
            val outcome = try {
                Result.success(block())
            } catch (e: Throwable) {
                Result.failure(e)
            }
            mainHandler.post {
                outcome.fold(
                    onSuccess = { result.success(it) },
                    onFailure = { result.error("ENGINE_ERROR", it.message ?: "خطای هسته اندروید", null) }
                )
            }
        }
    }

    private fun handleDownloadUpdate(call: MethodCall, result: MethodChannel.Result) {
        // URL and SHA-256 come from the engine's own Ed25519-verified manifest;
        // nothing from the method call is trusted for the download.
        ensureUpdateChannel()
        showUpdateNotification("در حال دانلود نسخه جدید MLZ VPN...", true, null)
        Thread {
            try {
                val raw = MlzCoreBridge.downloadUpdate(this, cacheDir.absolutePath)
                val obj = JSONObject(raw)
                if (obj.has("error")) {
                    throw IllegalStateException(obj.optString("error"))
                }
                val path = obj.optString("path")
                val apk = File(path)
                if (!apk.isFile || apk.length() <= 0L) {
                    throw IllegalStateException("فایل به‌روزرسانی پس از دانلود پیدا نشد.")
                }
                runOnUiThread {
                    showUpdateNotification("نسخه جدید دانلود شد؛ برای نصب ضربه بزنید.", false, apk)
                    val started = triggerApkInstall(apk)
                    val payload = JSONObject()
                        .put("path", path)
                        .put("bytes", apk.length())
                        .put("install_started", started)
                    result.success(payload.toString())
                }
            } catch (e: Throwable) {
                runOnUiThread {
                    showUpdateNotification("دریافت به‌روزرسانی ناموفق بود.", false, null)
                    result.error("UPDATE_FAILED", e.message ?: "دریافت به‌روزرسانی ناموفق بود.", null)
                }
            }
        }.start()
    }

    private fun ensureUpdateChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val mgr = getSystemService(NotificationManager::class.java)
            val channel = NotificationChannel(
                UPDATE_CHANNEL,
                "به‌روزرسانی برنامه",
                NotificationManager.IMPORTANCE_DEFAULT
            ).apply {
                description = "اطلاع‌رسانی دانلود و نصب نسخه جدید MLZ VPN"
            }
            mgr.createNotificationChannel(channel)
        }
    }

    private fun showUpdateNotification(text: String, ongoing: Boolean, apk: File?) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        val openIntent = Intent(this, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        }
        val contentIntent = if (apk != null) {
            installPendingIntent(apk)
        } else {
            PendingIntent.getActivity(
                this,
                0,
                openIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
        }
        val notification = NotificationCompat.Builder(this, UPDATE_CHANNEL)
            .setSmallIcon(
                if (ongoing) android.R.drawable.stat_sys_download
                else android.R.drawable.stat_sys_download_done
            )
            .setContentTitle("MLZ VPN")
            .setContentText(text)
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setContentIntent(contentIntent)
            .setOngoing(ongoing)
            .setAutoCancel(!ongoing)
            .setOnlyAlertOnce(ongoing)
            .setPriority(NotificationCompat.PRIORITY_DEFAULT)
            .build()
        getSystemService(NotificationManager::class.java).notify(UPDATE_NOTIFICATION_ID, notification)
    }

    private fun installPendingIntent(apk: File): PendingIntent {
        val uri = FileProvider.getUriForFile(this, "$packageName.fileprovider", apk)
        val intent = Intent(Intent.ACTION_INSTALL_PACKAGE).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        return PendingIntent.getActivity(
            this,
            42,
            intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
    }

    private fun canInstallPackages(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.O || packageManager.canRequestPackageInstalls()

    private fun triggerApkInstall(apkFile: File): Boolean {
        if (!apkFile.isFile || apkFile.length() <= 0L) {
            Toast.makeText(this, "فایل به‌روزرسانی معتبر نیست.", Toast.LENGTH_LONG).show()
            return false
        }
        if (!canInstallPackages()) {
            pendingInstallPath = apkFile.absolutePath
            awaitingInstallPermission = true
            Toast.makeText(
                this,
                "برای نصب به‌روزرسانی، اجازه نصب برنامه‌ها را برای MLZ VPN فعال کنید.",
                Toast.LENGTH_LONG
            ).show()
            startActivity(
                Intent(
                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:$packageName")
                )
            )
            return false
        }
        return try {
            val uri = FileProvider.getUriForFile(this, "$packageName.fileprovider", apkFile)
            val installIntent = Intent(Intent.ACTION_INSTALL_PACKAGE).apply {
                setDataAndType(uri, "application/vnd.android.package-archive")
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            startActivity(installIntent)
            true
        } catch (e: Throwable) {
            Toast.makeText(this, "بازکردن نصب‌کننده ناموفق بود: " + (e.message ?: "خطای نامشخص"), Toast.LENGTH_LONG).show()
            false
        }
    }

    override fun onResume() {
        super.onResume()
        if (!awaitingInstallPermission) return
        awaitingInstallPermission = false
        val path = pendingInstallPath
        pendingInstallPath = null
        if (path.isNullOrBlank()) return
        if (canInstallPackages()) {
            triggerApkInstall(File(path))
        } else {
            Toast.makeText(
                this,
                "اجازه نصب برنامه‌ها فعال نشد؛ از تنظیمات، نصب از این برنامه را مجاز کنید.",
                Toast.LENGTH_LONG
            ).show()
        }
    }
}
