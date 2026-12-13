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
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.View
import android.widget.Button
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

    private lateinit var usb: UsbManager
    private lateinit var tabShare: TextView
    private lateinit var tabUsb: TextView
    private lateinit var sharePanel: View
    private lateinit var usbPanel: View

    // USB panel
    private lateinit var status: TextView
    private lateinit var sub: TextView
    private lateinit var button: Button
    private lateinit var speed: TextView
    private lateinit var logView: TextView

    // Share panel
    private lateinit var shareStatus: TextView
    private lateinit var shareSub: TextView
    private lateinit var shareButton: Button
    private lateinit var useHotspot: CheckBox
    private lateinit var wifiName: TextView
    private lateinit var wifiPass: TextView
    private lateinit var codeView: TextView
    private lateinit var shareSpeed: TextView
    private lateinit var shareLog: TextView

    private val tr = Locale.getDefault().language == "tr"
    private fun t(en: String, trText: String) = if (tr) trText else en
    private val main = Handler(Looper.getMainLooper())
    private var lastDown = 0L
    private var lastUp = 0L

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        usb = getSystemService(USB_SERVICE) as UsbManager
        Mobile.init(filesDir.path, Tel)
        setContentView(buildUi())
        Tel.onChange = { render() }
        Share.onChange = { renderShare() }
        val filter = IntentFilter(ACTION_USB_PERMISSION)
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(permReceiver, filter, RECEIVER_NOT_EXPORTED)
        else registerReceiver(permReceiver, filter)
        // A Chromebook (or anything without a SIM) starts in USB mode.
        val isPhone = packageManager.hasSystemFeature(PackageManager.FEATURE_TELEPHONY) &&
            !packageManager.hasSystemFeature("org.chromium.arc")
        showTab(if (intent?.action == UsbManager.ACTION_USB_DEVICE_ATTACHED || !isPhone) "usb" else "share")
        render()
        renderShare()
        main.post(statsTick)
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

    private fun gradient() = GradientDrawable(
        GradientDrawable.Orientation.LEFT_RIGHT,
        intArrayOf(Color.parseColor("#22d3ee"), Color.parseColor("#6366f1"), Color.parseColor("#a855f7")),
    ).apply { cornerRadius = dp(14).toFloat() }

    private fun card() = GradientDrawable().apply {
        setColor(Color.parseColor("#1affffff"))
        setStroke(dp(1), Color.parseColor("#29ffffff"))
        cornerRadius = dp(16).toFloat()
    }

    private fun text(size: Float, color: String, bold: Boolean = false) = TextView(this).apply {
        textSize = size
        setTextColor(Color.parseColor(color))
        if (bold) setTypeface(typeface, Typeface.BOLD)
    }

    private fun bigButton(onClick: () -> Unit) = Button(this).apply {
        textSize = 16f
        setTextColor(Color.WHITE)
        isAllCaps = false
        background = gradient()
        setOnClickListener { onClick() }
    }

    private fun lp(h: Int = LinearLayout.LayoutParams.WRAP_CONTENT, top: Int = 0) =
        LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, h).apply { topMargin = dp(top) }

    private fun buildUi(): View {
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(24), dp(28), dp(24), dp(16))
            background = GradientDrawable(
                GradientDrawable.Orientation.TL_BR,
                intArrayOf(Color.parseColor("#0f1a3d"), Color.parseColor("#0a0c22"), Color.parseColor("#2a1052")),
            )
        }
        root.addView(text(26f, "#ffffff", true).apply { text = "TelTun" })
        root.addView(text(12f, "#8890b5").apply { text = "Made by Enes" })

        val tabs = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            background = card()
            setPadding(dp(4), dp(4), dp(4), dp(4))
        }
        fun tab(label: String, key: String) = TextView(this).apply {
            text = label
            textSize = 14f
            gravity = Gravity.CENTER
            setPadding(0, dp(10), 0, dp(10))
            setOnClickListener { showTab(key) }
        }
        tabShare = tab(t("Share", "Paylaş"), "share")
        tabUsb = tab(t("USB connect", "USB ile bağlan"), "usb")
        tabs.addView(tabShare, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        tabs.addView(tabUsb, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        root.addView(tabs, lp(top = 18))

        val frame = FrameLayout(this)
        sharePanel = buildSharePanel()
        usbPanel = buildUsbPanel()
        frame.addView(sharePanel)
        frame.addView(usbPanel)
        root.addView(frame, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
        return root
    }

    private fun showTab(key: String) {
        sharePanel.visibility = if (key == "share") View.VISIBLE else View.GONE
        usbPanel.visibility = if (key == "usb") View.VISIBLE else View.GONE
        for ((v, on) in listOf(tabShare to (key == "share"), tabUsb to (key == "usb"))) {
            v.background = if (on) gradient() else null
            v.setTextColor(if (on) Color.WHITE else Color.parseColor("#b7bde0"))
            v.setTypeface(null, if (on) Typeface.BOLD else Typeface.NORMAL)
        }
    }

    private fun buildSharePanel(): View {
        val p = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        shareStatus = text(22f, "#ffffff", true).apply { setPadding(0, dp(20), 0, dp(4)) }
        p.addView(shareStatus)
        shareSub = text(14f, "#b7bde0")
        p.addView(shareSub)
        shareButton = bigButton { onShareButton() }
        p.addView(shareButton, lp(dp(56), 18))
        useHotspot = CheckBox(this).apply {
            text = t("Open this phone's own Wi-Fi (local hotspot, no tethering)",
                "Telefonun kendi Wi-Fi'ını aç (yerel etkin nokta, paylaşım değil)")
            setTextColor(Color.parseColor("#b7bde0"))
            isChecked = getSharedPreferences("share", MODE_PRIVATE).getBoolean("hotspot", true)
            setOnCheckedChangeListener { _, c -> getSharedPreferences("share", MODE_PRIVATE).edit().putBoolean("hotspot", c).apply() }
        }
        p.addView(useHotspot, lp(top = 8))

        val box = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            background = card()
            setPadding(dp(18), dp(14), dp(18), dp(14))
        }
        box.addView(text(12f, "#8890b5").apply { text = t("Wi-Fi name", "Wi-Fi adı") })
        wifiName = text(17f, "#ffffff", true).apply { setTextIsSelectable(true) }
        box.addView(wifiName)
        box.addView(text(12f, "#8890b5").apply { text = t("Password", "Şifre"); setPadding(0, dp(10), 0, 0) })
        wifiPass = text(17f, "#ffffff", true).apply { setTextIsSelectable(true) }
        box.addView(wifiPass)
        box.addView(text(12f, "#8890b5").apply { text = t("Code for TelTun on the PC", "Bilgisayardaki TelTun için kod"); setPadding(0, dp(10), 0, 0) })
        val codeRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        codeView = text(34f, "#22d3ee", true).apply { letterSpacing = 0.15f }
        codeRow.addView(codeView, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        codeRow.addView(text(13f, "#a5b4fc").apply {
            text = t("New code", "Yeni kod")
            setPadding(dp(12), dp(8), 0, dp(8))
            setOnClickListener { Share.newCode(this@MainActivity); renderShare() }
        })
        box.addView(codeRow)
        p.addView(box, lp(top = 16))

        shareSpeed = text(16f, "#ffffff").apply { setPadding(0, dp(14), 0, dp(8)) }
        p.addView(shareSpeed)
        shareLog = text(11f, "#9aa3cc").apply { typeface = Typeface.MONOSPACE; setTextIsSelectable(true) }
        p.addView(ScrollView(this).apply { addView(shareLog) }, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
        return p
    }

    private fun buildUsbPanel(): View {
        val p = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        status = text(22f, "#ffffff", true).apply { setPadding(0, dp(20), 0, dp(4)) }
        p.addView(status)
        sub = text(14f, "#b7bde0")
        p.addView(sub)
        button = bigButton { onButton() }
        p.addView(button, lp(dp(56), 18))
        p.addView(CheckBox(this).apply {
            text = t("Block QUIC (faster for most sites)", "QUIC engelle (çoğu sitede daha hızlı)")
            setTextColor(Color.parseColor("#b7bde0"))
            isChecked = Tel.blockQuic
            setOnCheckedChangeListener { _, c -> Tel.blockQuic = c }
        }, lp(top = 8))
        speed = text(18f, "#ffffff").apply { setPadding(0, dp(18), 0, dp(10)) }
        p.addView(speed)
        logView = text(11f, "#9aa3cc").apply { typeface = Typeface.MONOSPACE; setTextIsSelectable(true) }
        p.addView(ScrollView(this).apply { addView(logView) }, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
        return p
    }

    // ---------- share mode ----------

    private fun mbps(bps: Double) = String.format(Locale.US, "%.1f", bps * 8 / 1e6)

    private val statsTick = object : Runnable {
        override fun run() {
            if (Share.state.on) {
                val j = JSONObject(Mobile.shareStats())
                val d = j.optLong("down"); val u = j.optLong("up")
                val links = j.optLong("links")
                shareSpeed.text = if (links > 0)
                    "↓ ${mbps((d - lastDown).toDouble())} Mbps    ↑ ${mbps((u - lastUp).toDouble())} Mbps    · ${j.optLong("streams")}"
                else t("Waiting for the PC…", "Bilgisayar bekleniyor…")
                shareSub.text = if (links > 0) t("PC connected.", "Bilgisayar bağlı.") else shareSub.text
                lastDown = d; lastUp = u
            }
            main.postDelayed(this, 1000)
        }
    }

    private fun renderShare() {
        val s = Share.state
        codeView.text = Share.code(this)
        shareStatus.text = if (s.on) t("Sharing", "Paylaşılıyor") else t("Not sharing", "Paylaşım kapalı")
        shareButton.text = if (s.on) t("Stop sharing", "Paylaşımı durdur") else t("Start sharing", "Paylaşımı başlat")
        useHotspot.isEnabled = !s.on
        wifiName.text = when {
            s.ssid.isNotEmpty() -> s.ssid
            s.on && useHotspot.isChecked && s.error.isEmpty() -> t("Opening…", "Açılıyor…")
            s.on -> t("Your hotspot or the same Wi-Fi", "Etkin noktan ya da aynı Wi-Fi")
            else -> "—"
        }
        wifiPass.text = s.pass.ifEmpty { "—" }
        shareSub.text = when {
            s.error.startsWith("hotspot") -> t(
                "Could not open the local Wi-Fi. Turn on your normal hotspot, or put both on the same Wi-Fi, then connect the PC to it.",
                "Yerel Wi-Fi açılamadı. Normal etkin noktanı aç ya da ikisini aynı Wi-Fi'a bağla, sonra bilgisayarı ona bağla.")
            s.error.isNotEmpty() -> s.error
            s.on -> t("Connect the PC to this Wi-Fi, open TelTun, choose Wi-Fi and press Connect.",
                "Bilgisayarı bu Wi-Fi'a bağla, TelTun'u aç, Wi-Fi'ı seç ve Bağlan'a bas.")
            else -> t("Your PC uses this phone's internet over Wi-Fi. No cable, no tethering.",
                "Bilgisayar bu telefonun internetini Wi-Fi ile kullanır. Kablo yok, internet paylaşımı yok.")
        }
        synchronized(Share.log) { shareLog.text = Share.log.joinToString("\n") }
    }

    private fun onShareButton() {
        if (Share.state.on) {
            startService(Intent(this, ShareService::class.java).setAction(ShareService.ACTION_STOP))
            return
        }
        val need = mutableListOf<String>()
        if (Build.VERSION.SDK_INT >= 33) {
            need += Manifest.permission.POST_NOTIFICATIONS
            if (useHotspot.isChecked) need += Manifest.permission.NEARBY_WIFI_DEVICES
        } else if (useHotspot.isChecked) {
            need += Manifest.permission.ACCESS_FINE_LOCATION
        }
        val missing = need.filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isNotEmpty()) requestPermissions(missing.toTypedArray(), REQ_SHARE) else startShare()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        if (requestCode == REQ_SHARE) startShare() // without the hotspot permission it falls back to "same Wi-Fi"
    }

    private fun startShare() {
        lastDown = 0; lastUp = 0
        val i = Intent(this, ShareService::class.java).putExtra(ShareService.EXTRA_HOTSPOT, useHotspot.isChecked)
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
        when (Tel.state) {
            "connected" -> {
                status.text = t("Connected", "Bağlı")
                sub.text = Tel.detail.ifEmpty { t("USB tunnel is open.", "USB tüneli açık.") }
                button.text = t("Disconnect", "Bağlantıyı kes")
                button.isEnabled = true
                speed.text = "↓ ${mbps(Tel.down)} Mbps    ↑ ${mbps(Tel.up)} Mbps    · ${Tel.streams}"
            }
            "connecting", "linked" -> {
                status.text = t("Connecting…", "Bağlanıyor…")
                val s = stepText[Tel.step]
                sub.text = when {
                    Tel.authPrompt -> t("Unlock the phone and tap \"Allow USB debugging\".",
                        "Telefonun kilidini aç ve \"USB hata ayıklamaya izin ver\"e dokun.")
                    s != null -> t(s.first, s.second)
                    Tel.state == "linked" -> t("Starting the VPN", "VPN başlatılıyor")
                    else -> ""
                }
                button.text = t("Please wait", "Bekle")
                button.isEnabled = false
                speed.text = ""
            }
            else -> {
                status.text = t("Not connected", "Bağlı değil")
                val e = errText[Tel.err]
                sub.text = when {
                    e != null -> t(e.first, e.second) + if (Tel.detail.isNotEmpty()) "\n${Tel.detail}" else ""
                    else -> t("Plug in your phone with USB and press Connect.", "Telefonu USB ile tak ve Bağlan'a bas.")
                }
                button.text = t("Connect", "Bağlan")
                button.isEnabled = true
                speed.text = ""
            }
        }
        synchronized(Tel.log) { logView.text = Tel.log.joinToString("\n") }
    }

    private fun onButton() {
        if (Tel.state == "connected") {
            startService(Intent(this, TunService::class.java).setAction(TunService.ACTION_STOP))
            return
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
