package app.teltun

import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import java.security.SecureRandom
import java.util.Locale

/** Share-mode state, shown by the screen and set by ShareService. */
data class State(
    val on: Boolean = false,
    val ssid: String = "",
    val pass: String = "",
    val freq: Int = 0, // MHz of the Wi-Fi, 0 = unknown
    val error: String = "",
)

object Share {
    @Volatile var state = State()
        private set
    val log = ArrayDeque<String>()
    var onChange: (() -> Unit)? = null
    private val main = Handler(Looper.getMainLooper())

    fun update(f: (State) -> State) {
        state = f(state)
        main.post { onChange?.invoke() }
    }

    fun log(line: String) {
        synchronized(log) {
            log.addLast(line)
            while (log.size > 200) log.removeFirst()
        }
        main.post { onChange?.invoke() }
    }

    /**
     * The 8-digit code: the Wi-Fi password and the TelTun code at once, so the
     * PC needs nothing else. Kept until the user asks for a new one.
     */
    fun code(ctx: Context): String {
        val p = ctx.getSharedPreferences("share", Context.MODE_PRIVATE)
        p.getString("code", null)?.takeIf { it.length == 8 }?.let { return it }
        return newCode(ctx)
    }

    fun newCode(ctx: Context): String {
        val c = String.format(Locale.US, "%08d", SecureRandom().nextInt(100_000_000))
        ctx.getSharedPreferences("share", Context.MODE_PRIVATE).edit().putString("code", c).apply()
        return c
    }

    fun deviceName(): String = "${Build.MANUFACTURER} ${Build.MODEL}".trim()

    fun t(ctx: Context, en: String, tr: String) =
        if (ctx.resources.configuration.locales[0].language == "tr") tr else en
}
