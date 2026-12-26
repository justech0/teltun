package app.teltun

import android.Manifest
import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.hardware.usb.UsbDevice
import android.hardware.usb.UsbManager
import android.net.VpnService
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.Gravity
import android.view.View
import android.view.WindowInsets
import android.widget.CheckBox
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import app.teltun.mobile.Mobile
import org.json.JSONObject
import java.util.Locale

/**
 * Two modes, one app:
 * - Share (on a phone): this phone's internet for a PC over Wi-Fi.
 * - USB (on a Chromebook): a phone's internet for this device over USB.
 */
class MainActivity : Activity() {

    /** One screen: big button, title, a line under it, speed, logs. */
    private inner class Screen {
        lateinit var root: LinearLayout
        lateinit var power: PowerButton
        lateinit var title: TextView
        lateinit var sub: TextView
        lateinit var speedRow: LinearLayout
        lateinit var down: TextView
        lateinit var up: TextView
        lateinit var log: TextView
    }

    private lateinit var usb: UsbManager
    private lateinit var switchMode: TextView
    private val share = Screen()
    private val usbScreen = Screen()
    private var mode = "share"

    // share screen extras
    private lateinit var codeView: TextView
    private lateinit var codeHint: TextView
    private lateinit var wifiLine: TextView
    private lateinit var newCode: TextView
    private var note = "" // a one-off line, e.g. "turn on Wi-Fi first"
    private var links = 0L

    private val tr = Locale.getDefault().language == "tr"
    private fun t(en: String, trText: String) = if (tr) trText else en
    private val main = Handler(Looper.getMainLooper())
    private var lastDown = 0L
    private var lastUp = 0L

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        usb = getSystemService(USB_SERVICE) as UsbManager
        Mobile.init(filesDir.path, Tel)
        window.setBackgroundDrawable(GradientDrawable(
            GradientDrawable.Orientation.TL_BR,
            intArrayOf(Color.parseColor("#101a40"), Color.parseColor("#0a0c22"), Color.parseColor("#241048")),
        ))
        setContentView(buildUi())
        Tel.onChange = { render() }
        Share.onChange = { renderShare() }
        val filter = IntentFilter(ACTION_USB_PERMISSION)
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(permReceiver, filter, RECEIVER_NOT_EXPORTED)
        else registerReceiver(permReceiver, filter)
        // A Chromebook (or anything without a SIM) starts in USB mode.
        val isPhone = packageManager.hasSystemFeature(PackageManager.FEATURE_TELEPHONY) &&
            !packageManager.hasSystemFeature("org.chromium.arc")
        show(if (intent?.action == UsbManager.ACTION_USB_DEVICE_ATTACHED || !isPhone) "usb" else "share")
        render()
        renderShare()
        main.post(statsTick)
    }

    override fun onResume() {
        super.onResume()
        if (note.isNotEmpty() && wifiOn()) { note = ""; renderShare() }
    }

    override fun onDestroy() {
        unregisterReceiver(permReceiver)
        Tel.onChange = null
        Share.onChange = null
        main.removeCallbacks(statsTick)
        super.onDestroy()
    }

    // ---------- UI ----------

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    private fun glass(radius: Int = 20) = GradientDrawable().apply {
        setColor(Color.parseColor("#14ffffff"))
        setStroke(dp(1), Color.parseColor("#24ffffff"))
        cornerRadius = dp(radius).toFloat()
    }

    private fun text(size: Float, color: String, bold: Boolean = false) = TextView(this).apply {
        textSize = size
        setTextColor(Color.parseColor(color))
        if (bold) setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL))
    }

    private fun lp(top: Int = 0, w: Int = LinearLayout.LayoutParams.MATCH_PARENT) =
        LinearLayout.LayoutParams(w, LinearLayout.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(top) }

    private fun buildUi(): View {
        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        // Base margins; on Android 15+ (edge-to-edge) the listener below
        // adds the system bars to them. Older phones never call it.
        root.setPadding(dp(22), dp(14), dp(22), dp(10))
        root.setOnApplyWindowInsetsListener { v, ins ->
            val top: Int
            val bottom: Int
            if (Build.VERSION.SDK_INT >= 30) {
                val b = ins.getInsets(WindowInsets.Type.systemBars())
                top = b.top; bottom = b.bottom
            } else {
                @Suppress("DEPRECATION")
                top = ins.systemWindowInsetTop
                @Suppress("DEPRECATION")
                bottom = ins.systemWindowInsetBottom
            }
            v.setPadding(dp(22), top + dp(14), dp(22), bottom + dp(10))
            ins
        }

        val head = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        head.addView(text(22f, "#ffffff", true).apply { text = "TelTun" },
            LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        switchMode = text(14f, "#8f97c4").apply {
            setPadding(dp(12), dp(8), 0, dp(8))
            setOnClickListener { show(if (mode == "share") "usb" else "share") }
        }
        head.addView(switchMode)
        root.addView(head)

        val frame = FrameLayout(this)
        frame.addView(buildShare())
        frame.addView(buildUsb())
        root.addView(frame, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
        root.addView(text(11f, "#5d6590").apply { text = "Made by Enes"; gravity = Gravity.CENTER }, lp(6))
        return root
    }

    /** The parts both screens share, top to bottom. Extra views go in [middle]. */
    private fun screen(s: Screen, onPower: () -> Unit, middle: (LinearLayout) -> Unit): View {
        val col = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            setPadding(0, dp(8), 0, dp(16))
        }
        s.power = PowerButton(this).apply { setOnClickListener { onPower() } }
        col.addView(s.power, lp(18, LinearLayout.LayoutParams.WRAP_CONTENT))
        s.title = text(24f, "#ffffff", true).apply { gravity = Gravity.CENTER }
        col.addView(s.title, lp(18))
        s.sub = text(14f, "#aab2dc").apply { gravity = Gravity.CENTER; setLineSpacing(0f, 1.15f) }
        col.addView(s.sub, lp(6))
        middle(col)

        s.speedRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        fun tile(label: String, arrow: String): TextView {
            val box = LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                background = glass(18)
                setPadding(dp(16), dp(12), dp(16), dp(12))
            }
            box.addView(text(12f, "#8f97c4").apply { text = "$arrow  $label" })
            val v = text(26f, "#ffffff", true)
            box.addView(v)
            s.speedRow.addView(box, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply {
                if (s.speedRow.childCount > 0) leftMargin = dp(10)
            })
            return v
        }
        s.down = tile(t("Download", "İndirme"), "↓")
        s.up = tile(t("Upload", "Yükleme"), "↑")
        col.addView(s.speedRow, lp(18))

        val logs = text(13f, "#8f97c4").apply {
            text = t("Logs", "Kayıtlar")
            setPadding(dp(4), dp(10), dp(4), dp(6))
        }
        s.log = text(11f, "#8f97c4").apply {
            typeface = Typeface.MONOSPACE
            setTextIsSelectable(true)
            visibility = View.GONE
            background = glass(14)
            setPadding(dp(12), dp(10), dp(12), dp(10))
        }
        logs.setOnClickListener { s.log.visibility = if (s.log.visibility == View.VISIBLE) View.GONE else View.VISIBLE }
        col.addView(logs, lp(14, LinearLayout.LayoutParams.WRAP_CONTENT))
        col.addView(s.log, lp(2))

        s.root = col
        return ScrollView(this).apply { isVerticalScrollBarEnabled = false; addView(col) }
    }

    private fun buildShare(): View = screen(share, { onShareButton() }) { col ->
        val card = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            background = glass()
            setPadding(dp(18), dp(16), dp(18), dp(16))
        }
        codeHint = text(13f, "#8f97c4").apply { gravity = Gravity.CENTER; text = t("Code for TelTun on the PC", "Bilgisayardaki TelTun'a yazılacak kod") }
        card.addView(codeHint)
        codeView = text(40f, "#ffffff").apply {
            typeface = Typeface.create(Typeface.MONOSPACE, Typeface.BOLD)
            letterSpacing = 0.06f
            gravity = Gravity.CENTER
            setTextIsSelectable(true)
        }
        card.addView(codeView, lp(4))
        wifiLine = text(12f, "#8f97c4").apply { gravity = Gravity.CENTER }
        card.addView(wifiLine, lp(4))
        newCode = text(13f, "#a5b4fc").apply {
            text = t("New code", "Yeni kod")
            setPadding(dp(12), dp(8), dp(12), 0)
            setOnClickListener { Share.newCode(this@MainActivity); renderShare() }
        }
        card.addView(newCode, lp(0, LinearLayout.LayoutParams.WRAP_CONTENT))
        col.addView(card, lp(22))
    }

    private fun buildUsb(): View = screen(usbScreen, { onButton() }) { col ->
        col.addView(CheckBox(this).apply {
            text = t("Block QUIC (faster for most sites)", "QUIC engelle (çoğu sitede daha hızlı)")
            setTextColor(Color.parseColor("#aab2dc"))
            isChecked = Tel.blockQuic
            setOnCheckedChangeListener { _, c -> Tel.blockQuic = c }
        }, lp(14, LinearLayout.LayoutParams.WRAP_CONTENT))
    }

    private fun show(key: String) {
        mode = key
        (share.root.parent as View).visibility = if (key == "share") View.VISIBLE else View.GONE
        (usbScreen.root.parent as View).visibility = if (key == "usb") View.VISIBLE else View.GONE
        switchMode.text = if (key == "share") t("USB connect", "USB ile bağlan") else t("Share", "Paylaş")
    }

    private fun mbps(bps: Double) = String.format(Locale.US, "%.1f", bps * 8 / 1e6)

    private fun speeds(s: Screen, down: Double, up: Double) {
        s.speedRow.visibility = View.VISIBLE
        s.down.text = mbps(down) + " Mbps"
        s.up.text = mbps(up) + " Mbps"
    }

    // ---------- share mode ----------

    private val statsTick = object : Runnable {
        override fun run() {
            if (Share.state.on) {
                val j = JSONObject(Mobile.shareStats())
                val d = j.optLong("down"); val u = j.optLong("up")
                val l = j.optLong("links")
                if (lastDown > 0 || lastUp > 0) speeds(share, (d - lastDown).toDouble(), (u - lastUp).toDouble())
                lastDown = d; lastUp = u
                if ((l > 0) != (links > 0)) { links = l; renderShare() } else links = l
            }
            main.postDelayed(this, 1000)
        }
    }

    private fun wifiOn() = (applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager).isWifiEnabled

    private fun renderShare() {
        val s = Share.state
        codeView.text = Share.code(this).chunked(4).joinToString(" ")
        newCode.visibility = if (s.on) View.GONE else View.VISIBLE
        val band = when {
            s.freq > 4900 -> " · 5 GHz"
            s.freq in 2400..2500 -> " · 2.4 GHz"
            else -> ""
        }
        wifiLine.text = when {
            s.ssid.isEmpty() -> ""
            s.ssid == ShareService.SSID -> "Wi-Fi: ${s.ssid}$band"
            // Android 9 and older choose their own name and password.
            else -> "Wi-Fi: ${s.ssid}$band\n" + t("Password", "Şifre") + ": ${s.pass}"
        }
        wifiLine.visibility = if (s.ssid.isEmpty()) View.GONE else View.VISIBLE

        val err = shareError(s.error)
        when {
            !s.on -> {
                share.power.look = PowerButton.Look.OFF
                share.title.text = t("Tap to share", "Paylaşmak için dokun")
                share.sub.text = note.ifEmpty {
                    t("Your PC uses this phone's internet over Wi-Fi. The phone opens every connection itself.",
                        "Bilgisayar bu telefonun internetini Wi-Fi ile kullanır. Bağlantıları telefon kendisi açar.")
                }
                share.speedRow.visibility = View.GONE
            }
            err != null -> {
                share.power.look = PowerButton.Look.ON
                share.title.text = t("Wi-Fi did not open", "Wi-Fi açılamadı")
                share.sub.text = err
            }
            s.ssid.isEmpty() -> {
                share.power.look = PowerButton.Look.BUSY
                share.title.text = t("Opening Wi-Fi…", "Wi-Fi açılıyor…")
                share.sub.text = ""
            }
            links > 0 -> {
                share.power.look = PowerButton.Look.ON
                share.title.text = t("PC connected", "Bilgisayar bağlı")
                share.sub.text = t("You can lock the phone.", "Telefonu kilitleyebilirsin.")
            }
            else -> {
                share.power.look = PowerButton.Look.ON
                share.title.text = t("Waiting for the PC", "Bilgisayar bekleniyor")
                share.sub.text = t("In TelTun on the PC choose Wi-Fi and type this code.",
                    "Bilgisayardaki TelTun'da Wi-Fi'ı seç ve bu kodu yaz.")
                share.speedRow.visibility = View.GONE
            }
        }
        synchronized(Share.log) { share.log.text = Share.log.joinToString("\n") }
    }

    private fun shareError(e: String): String? = when {
        e.isEmpty() -> null
        e == "wifi-off" -> t("Turn on Wi-Fi (it does not need to join a network). Sharing goes on by itself.",
            "Wi-Fi'ı aç (bir ağa bağlanması gerekmez). Paylaşım kendisi devam eder.")
        e == "direct:permission" -> t("TelTun needs the Nearby devices permission to open its Wi-Fi.",
            "TelTun'un Wi-Fi açabilmesi için Yakındaki cihazlar izni gerekli.")
        e.startsWith("direct:") -> t("If the phone's hotspot is on, turn it off. Then stop and start again.",
            "Telefonun etkin noktası açıksa kapat. Sonra durdurup tekrar başlat.") + " (${e.removePrefix("direct:")})"
        else -> e
    }

    private fun onShareButton() {
        if (Share.state.on) {
            startService(Intent(this, ShareService::class.java).setAction(ShareService.ACTION_STOP))
            return
        }
        if (!wifiOn()) {
            note = t("Turn on Wi-Fi first. It does not need to join a network.",
                "Önce Wi-Fi'ı aç. Bir ağa bağlanması gerekmez.")
            renderShare()
            startActivity(Intent(if (Build.VERSION.SDK_INT >= 29) Settings.Panel.ACTION_WIFI else Settings.ACTION_WIFI_SETTINGS))
            return
        }
        note = ""
        val need = if (Build.VERSION.SDK_INT >= 33)
            listOf(Manifest.permission.POST_NOTIFICATIONS, Manifest.permission.NEARBY_WIFI_DEVICES)
        else listOf(Manifest.permission.ACCESS_FINE_LOCATION)
        val missing = need.filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isNotEmpty()) requestPermissions(missing.toTypedArray(), REQ_SHARE) else startShare()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        if (requestCode == REQ_SHARE) startShare() // a missing permission shows as an error on screen
    }

    private fun startShare() {
        lastDown = 0; lastUp = 0; links = 0
        val i = Intent(this, ShareService::class.java)
        if (Build.VERSION.SDK_INT >= 26) startForegroundService(i) else startService(i)
    }

    // ---------- USB mode (Chromebook) ----------

    private val errText: Map<String, Pair<String, String>> = mapOf(
        "errNoDevice" to ("No phone found. Plug it in and turn on USB debugging." to
            "Telefon bulunamadı. Tak ve USB hata ayıklamayı aç."),
        "errUsbPermission" to ("USB access was not allowed." to "USB erişimine izin verilmedi."),
        "errUsb" to ("Could not open the phone over USB." to "Telefon USB üzerinden açılamadı."),
        "errUnauthorized" to ("The phone did not allow this device. Tap \"Allow\" on the phone." to
            "Telefon bu cihaza izin vermedi. Telefonda \"İzin ver\"e dokun."),
        "errPush" to ("Could not send the helper to the phone." to "Yardımcı telefona gönderilemedi."),
        "errPhone" to ("The helper did not start on the phone." to "Yardımcı telefonda başlamadı."),
        "errLink" to ("Could not open the USB link." to "USB hattı açılamadı."),
        "errTest" to ("The phone has no internet. Check mobile data." to "Telefonda internet yok. Mobil veriyi kontrol et."),
        "errTun" to ("Could not start the VPN." to "VPN başlatılamadı."),
        "lost" to ("The link was lost." to "Bağlantı koptu."),
    )

    private val stepText: Map<String, Pair<String, String>> = mapOf(
        "stepDevice" to ("Talking to the phone" to "Telefonla konuşuluyor"),
        "stepPush" to ("Sending helper to the phone" to "Yardımcı telefona gönderiliyor"),
        "stepPhone" to ("Starting helper on the phone" to "Telefonda yardımcı başlıyor"),
        "stepLink" to ("Opening the USB link" to "USB hattı açılıyor"),
        "stepTest" to ("Testing the internet" to "İnternet deneniyor"),
    )

    private fun render() {
        val s = usbScreen
        when (Tel.state) {
            "connected" -> {
                s.power.look = PowerButton.Look.ON
                s.title.text = t("Connected", "Bağlı")
                s.sub.text = Tel.detail.ifEmpty { t("USB tunnel is open.", "USB tüneli açık.") }
                speeds(s, Tel.down, Tel.up)
            }
            "connecting", "linked" -> {
                s.power.look = PowerButton.Look.BUSY
                s.title.text = t("Connecting…", "Bağlanıyor…")
                val st = stepText[Tel.step]
                s.sub.text = when {
                    Tel.authPrompt -> t("Unlock the phone and tap \"Allow USB debugging\".",
                        "Telefonun kilidini aç ve \"USB hata ayıklamaya izin ver\"e dokun.")
                    st != null -> t(st.first, st.second)
                    Tel.state == "linked" -> t("Starting the VPN", "VPN başlatılıyor")
                    else -> ""
                }
                s.speedRow.visibility = View.GONE
            }
            else -> {
                s.power.look = PowerButton.Look.OFF
                s.title.text = t("Tap to connect", "Bağlanmak için dokun")
                val e = errText[Tel.err]
                s.sub.text = when {
                    e != null -> t(e.first, e.second) + if (Tel.detail.isNotEmpty()) "\n${Tel.detail}" else ""
                    else -> t("Plug in your phone with USB.", "Telefonu USB ile tak.")
                }
                s.speedRow.visibility = View.GONE
            }
        }
        synchronized(Tel.log) { s.log.text = Tel.log.joinToString("\n") }
    }

    private fun onButton() {
        when (Tel.state) {
            "connected" -> {
                startService(Intent(this, TunService::class.java).setAction(TunService.ACTION_STOP))
                return
            }
            "connecting", "linked" -> return
        }
        val dev = UsbLink.findPhone(usb)
        if (dev == null) {
            Tel.fail("errNoDevice", "")
            return
        }
        if (usb.hasPermission(dev)) openAndConnect(dev) else askPermission(dev)
    }

    private fun askPermission(dev: UsbDevice) {
        val flags = if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
        val pi = PendingIntent.getBroadcast(this, 0, Intent(ACTION_USB_PERMISSION).setPackage(packageName), flags)
        usb.requestPermission(dev, pi)
    }

    private val permReceiver = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) {
            val dev = if (Build.VERSION.SDK_INT >= 33) i.getParcelableExtra(UsbManager.EXTRA_DEVICE, UsbDevice::class.java)
            else @Suppress("DEPRECATION") i.getParcelableExtra(UsbManager.EXTRA_DEVICE)
            if (i.getBooleanExtra(UsbManager.EXTRA_PERMISSION_GRANTED, false) && dev != null) openAndConnect(dev)
            else Tel.fail("errUsbPermission", "")
        }
    }

    private fun openAndConnect(dev: UsbDevice) {
        val link = try {
            UsbLink.open(usb, dev)
        } catch (e: Exception) {
            Tel.fail("errUsb", e.message ?: "")
            return
        }
        Tel.link = link
        Tel.onStatus("connecting", "stepDevice", "", "")
        Thread {
            try {
                Mobile.connect(link)
                runOnUiThread { startVpn() }
            } catch (_: Exception) {
                // the engine already reported the error
            }
        }.start()
    }

    private fun startVpn() {
        val ask = VpnService.prepare(this)
        if (ask != null) startActivityForResult(ask, REQ_VPN) else onActivityResult(REQ_VPN, RESULT_OK, null)
    }

    @Deprecated("Activity result API is fine for this single request")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != REQ_VPN) return
        if (resultCode == RESULT_OK) startService(Intent(this, TunService::class.java))
        else {
            Mobile.stop()
            Tel.fail("errTun", t("VPN permission was not given", "VPN izni verilmedi"))
        }
    }

    companion object {
        private const val ACTION_USB_PERMISSION = "app.teltun.USB_PERMISSION"
        private const val REQ_VPN = 7
        private const val REQ_SHARE = 8
    }
}
