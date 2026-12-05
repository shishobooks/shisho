package com.shishobooks.shisho.core

import kotlin.math.hypot
import kotlin.math.max

/** Which link a tap on a reader's page follows, from the boxes the page reports. */
object ReaderLinks {
    /**
     * The link nearest to (x, y) within slop, or noteSlop for a note
     * reference, by the id the page knows it by. Each box is x, y, width,
     * height, the id, and 1 for a note reference, in the page's CSS pixels.
     */
    fun nearest(boxes: List<List<Double>>, x: Double, y: Double, slop: Double, noteSlop: Double): Int? {
        var best: Pair<Int, Double>? = null
        for (box in boxes) {
            if (box.size < 5) continue
            val dx = max(max(box[0] - x, 0.0), x - (box[0] + box[2]))
            val dy = max(max(box[1] - y, 0.0), y - (box[1] + box[3]))
            val distance = hypot(dx, dy)
            val reach = if (box.size > 5 && box[5] == 1.0) max(slop, noteSlop) else slop
            if (distance <= reach && distance < (best?.second ?: Double.POSITIVE_INFINITY)) best = box[4].toInt() to distance
        }
        return best?.first
    }
}
