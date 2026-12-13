package app.teltun

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.net.wifi.p2p.WifiP2pConfig
import android.net.wifi.p2p.WifiP2pManager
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
 * The Wi-Fi is a Wi-Fi Direct group named [SSID] whose password is the
 * 8-digit code, on 5 GHz when the phone can: the PC joins it like any Wi-Fi.
 */
class ShareService : Service(), ShareLog {

    private var p2p: WifiP2pManager? = null
    private var channel: WifiP2pManager.Channel? = null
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
        if (Share.state.on) return START_STICKY
        startInForeground()
        holdLocks()
        val code = Share.code(this)
        try {
            Mobile.startShare(code, Share.deviceName(), this)
        } catch (e: Exception) {
            Share.update { it.copy(error = e.message ?: "start failed") }
            stopSelf()
            return START_NOT_STICKY
        }
        Share.update { State(on = true) }
        startDirect(code)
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

    // ---------- Wi-Fi Direct ----------

    private fun startDirect(code: String) {
        val wm = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
        if (!wm.isWifiEnabled) {
            Share.update { it.copy(error = "wifi-off") }
            return
        }
        val m = getSystemService(Context.WIFI_P2P_SERVICE) as? WifiP2pManager
        if (m == null) {
            Share.update { it.copy(error = "direct:unsupported") }
            return
        }
        val ch = m.initialize(this, mainLooper, null)
        p2p = m
        channel = ch
        // Drop a group left from an earlier run, then create ours.
        try {
            m.removeGroup(ch, object : WifiP2pManager.ActionListener {
                override fun onSuccess() = createGroup(m, ch, code, true)
                override fun onFailure(reason: Int) = createGroup(m, ch, code, true)
            })
        } catch (e: SecurityException) {
            Share.update { it.copy(error = "direct:permission") }
        }
    }

    private fun createGroup(m: WifiP2pManager, ch: WifiP2pManager.Channel, code: String, want5: Boolean) {
        val listener = object : WifiP2pManager.ActionListener {
            override fun onSuccess() {
                main.postDelayed({ readGroup(m, ch, 0) }, 700)
            }

            override fun onFailure(reason: Int) {
                // 5 GHz is not possible on every phone: try again on any band.
                if (want5 && Build.VERSION.SDK_INT >= 29) createGroup(m, ch, code, false)
                else Share.update { it.copy(error = "direct:$reason") }
            }
        }
        try {
            if (Build.VERSION.SDK_INT >= 29) {
                val band = if (want5) WifiP2pConfig.GROUP_OWNER_BAND_5GHZ else WifiP2pConfig.GROUP_OWNER_BAND_AUTO
                val cfg = WifiP2pConfig.Builder()
                    .setNetworkName(SSID)
                    .setPassphrase(code)
                    .setGroupOperatingBand(band)
                    .enablePersistentMode(false)
                    .build()
                m.createGroup(ch, cfg, listener)
            } else {
                m.createGroup(ch, listener) // Android 9 and older: the phone picks name and password
            }
        } catch (e: SecurityException) {
            Share.update { it.copy(error = "direct:permission") }
        }
    }

    private fun readGroup(m: WifiP2pManager, ch: WifiP2pManager.Channel, tries: Int) {
        try {
            m.requestGroupInfo(ch) { g ->
                if (g == null) {
                    if (tries < 5) main.postDelayed({ readGroup(m, ch, tries + 1) }, 600)
                    return@requestGroupInfo
                }
                val freq = if (Build.VERSION.SDK_INT >= 29) g.frequency else 0
                Share.update { it.copy(ssid = g.networkName ?: "", pass = g.passphrase ?: "", freq = freq, error = "") }
                Share.log("Wi-Fi: ${g.networkName} ${if (freq > 0) "$freq MHz" else ""}")
            }
        } catch (e: SecurityException) {
            Share.update { it.copy(error = "direct:permission") }
        }
    }

    override fun onShareLog(line: String) = Share.log(line)

    override fun onDestroy() {
        Mobile.stopShare()
        val m = p2p
        val ch = channel
        if (m != null && ch != null) {
            runCatching { m.removeGroup(ch, null) }
            if (Build.VERSION.SDK_INT >= 27) runCatching { ch.close() }
        }
        runCatching { wake?.release() }
        runCatching { wifiLock?.release() }
        runCatching { mcast?.release() }
        Share.update { State() }
        super.onDestroy()
    }

    companion object {
        const val ACTION_STOP = "app.teltun.SHARE_STOP"
        const val SSID = "DIRECT-TT-TelTun" // = wire.WifiSSID on the PC
        private const val CHANNEL = "share"
        private const val NOTE_ID = 7
    }
}
