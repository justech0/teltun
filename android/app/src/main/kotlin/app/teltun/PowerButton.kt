package app.teltun

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.SweepGradient
import android.view.View

/**
 * The big round button: a glass disc with a power sign. Off: a quiet ring.
 * On: a cyan-indigo-violet ring and a bright sign. Busy: the ring half lit.
 */
class PowerButton(ctx: Context) : View(ctx) {

    enum class Look { OFF, BUSY, ON }

    var look = Look.OFF
        set(v) { field = v; invalidate() }

    private val d = ctx.resources.displayMetrics.density
    private val ring = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE; strokeCap = Paint.Cap.ROUND }
    private val disc = Paint(Paint.ANTI_ALIAS_FLAG)
    private val icon = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE; strokeCap = Paint.Cap.ROUND }
    private val box = RectF()
    private val colors = intArrayOf(
        Color.parseColor("#22d3ee"), Color.parseColor("#6366f1"),
        Color.parseColor("#a855f7"), Color.parseColor("#22d3ee"),
    )

    init {
        isClickable = true
        isFocusable = true
    }

    override fun onMeasure(w: Int, h: Int) {
        val size = (190 * d).toInt()
        setMeasuredDimension(resolveSize(size, w), resolveSize(size, h))
    }

    override fun setPressed(pressed: Boolean) {
        super.setPressed(pressed)
        animate().scaleX(if (pressed) 0.96f else 1f).scaleY(if (pressed) 0.96f else 1f).setDuration(90).start()
    }

    override fun onDraw(c: Canvas) {
        val cx = width / 2f
        val cy = height / 2f
        val r = minOf(width, height) / 2f - 8 * d
        val stroke = 7 * d

        // disc
        disc.color = Color.parseColor(if (look == Look.ON) "#26333a8a" else "#14ffffff")
        c.drawCircle(cx, cy, r, disc)

        // ring
        ring.strokeWidth = stroke
        box.set(cx - r, cy - r, cx + r, cy + r)
        when (look) {
            Look.OFF -> {
                ring.shader = null
                ring.color = Color.parseColor("#2effffff")
                c.drawCircle(cx, cy, r, ring)
            }
            Look.BUSY -> {
                ring.shader = null
                ring.color = Color.parseColor("#2effffff")
                c.drawCircle(cx, cy, r, ring)
                ring.color = Color.WHITE // the shader is drawn at the paint alpha
                ring.shader = SweepGradient(cx, cy, colors, null)
                c.drawArc(box, -90f, 200f, false, ring)
            }
            Look.ON -> {
                ring.color = Color.WHITE
                ring.shader = SweepGradient(cx, cy, colors, null)
                c.drawCircle(cx, cy, r, ring)
            }
        }

        // power sign
        val ir = r * 0.30f
        icon.strokeWidth = 6 * d
        icon.color = Color.parseColor(if (look == Look.ON) "#ffffff" else "#aab2dc")
        box.set(cx - ir, cy - ir + 4 * d, cx + ir, cy + ir + 4 * d)
        c.drawArc(box, -55f, 290f, false, icon)
        c.drawLine(cx, cy - ir - 6 * d, cx, cy + 2 * d, icon)
    }
}
