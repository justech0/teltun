package app.teltun

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.SoftApConfiguration
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import app.teltun.mobile.Mobile
import app.teltun.mobile.ShareLog

/**
 * Share mode: this phone serves a PC over Wi-Fi. The PC's connections are
 * opened here, by this app, over the phone's mobile data; the Wi-Fi only
 * carries them between the PC and the phone (no tethering).
 *
 * Optionally starts a local-only hotspot: a Wi-Fi the PC can join that does
 * not share the phone's internet by itself.
 */
class ShareService : Service(), ShareLog {

    private var hotspot: WifiManager.LocalOnlyHotspotReservation? = null
    private var wake: PowerManager.WakeLock? = null
    private var wifiLock: WifiManager.WifiLock? = null
    private var mcast: WifiManager.MulticastLock? = null
    private val main = Handler(Looper.getMainLooper())

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopSelf()
            return START_NOT_STICKY
        }
        val useHotspot = intent?.getBooleanExtra(EXTRA_HOTSPOT, true) ?: true
        startInForeground()
        holdLocks()
        try {
            Mobile.startShare(Share.code(this), Share.deviceName(), this)
        } catch (e: Exception) {
            Share.update { it.copy(error = e.message ?: "start failed") }
            stopSelf()
            return START_NOT_STICKY
        }
        Share.update { it.copy(on = true, error = "") }
        if (useHotspot) startHotspot() else Share.update { it.copy(ssid = "", pass = "") }
        return START_STICKY
    }

    private fun startInForeground() {
        val nm = getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= 26) {
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "TelTun", NotificationManager.IMPORTANCE_LOW))
        }
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE)
        val stop = PendingIntent.getService(this, 1, Intent(this, ShareService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_IMMUTABLE)
        val n = (if (Build.VERSION.SDK_INT >= 26) Notification.Builder(this, CHANNEL) else Notification.Builder(this))
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle("TelTun")
            .setContentText(Share.t(this, "Sharing this phone's internet over Wi-Fi", "Bu telefonun interneti Wi-Fi ile paylaşılıyor"))
            .setContentIntent(open)
            .addAction(Notification.Action.Builder(null, Share.t(this, "Stop", "Durdur"), stop).build())
            .setOngoing(true)
            .build()
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(NOTE_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
        } else {
            startForeground(NOTE_ID, n)
        }
    }

    /** Keep the CPU and the Wi-Fi radio awake while a PC uses the phone. */
    private fun holdLocks() {
        val pm = getSystemService(Context.POWER_SERVICE) as PowerManager
        wake = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "teltun:share").apply { acquire() }
        val wm = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        @Suppress("DEPRECATION")
        val mode = if (Build.VERSION.SDK_INT >= 29) WifiManager.WIFI_MODE_FULL_LOW_LATENCY else WifiManager.WIFI_MODE_FULL_HIGH_PERF
        wifiLock = wm.createWifiLock(mode, "teltun:share").apply { acquire() }
        mcast = wm.createMulticastLock("teltun:discovery").apply { acquire() } // lets broadcasts in
    }

    private fun startHotspot() {
        val wm = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        try {
            wm.startLocalOnlyHotspot(object : WifiManager.LocalOnlyHotspotCallback() {
                override fun onStarted(reservation: WifiManager.LocalOnlyHotspotReservation) {
                    hotspot = reservation
                    var ssid = ""
                    var pass = ""
                    if (Build.VERSION.SDK_INT >= 30) {
                        val c: SoftApConfiguration = reservation.softApConfiguration
                        ssid = if (Build.VERSION.SDK_INT >= 33) c.wifiSsid?.toString()?.trim('"') ?: "" else @Suppress("DEPRECATION") (c.ssid ?: "")
                        pass = c.passphrase ?: ""
                    } else {
                        @Suppress("DEPRECATION")
                        reservation.wifiConfiguration?.let { ssid = it.SSID ?: ""; pass = it.preSharedKey ?: "" }
                    }
                    Share.update { it.copy(ssid = ssid, pass = pass, error = "") }
                }

                override fun onFailed(reason: Int) {
                    Share.update { it.copy(error = "hotspot:$reason") }
                }

                override fun onStopped() {
                    Share.update { it.copy(ssid = "", pass = "") }
                }
            }, main)
        } catch (e: SecurityException) {
            Share.update { it.copy(error = "hotspot-permission") }
        } catch (e: IllegalStateException) {
            Share.update { it.copy(error = "hotspot:busy") }
        }
    }

    override fun onShareLog(line: String) = Share.log(line)

    override fun onDestroy() {
        Mobile.stopShare()
        runCatching { hotspot?.close() }
        runCatching { wake?.release() }
        runCatching { wifiLock?.release() }
        runCatching { mcast?.release() }
        Share.update { State() }
        super.onDestroy()
    }

    companion object {
        const val ACTION_STOP = "app.teltun.SHARE_STOP"
        const val EXTRA_HOTSPOT = "hotspot"
        private const val CHANNEL = "share"
        private const val NOTE_ID = 7
    }
}
