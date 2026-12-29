package com.netspline.app.media

import okio.ByteString
import java.nio.ByteBuffer
import java.nio.CharBuffer
import java.nio.charset.Charset
import java.nio.charset.CharsetDecoder
import java.nio.charset.CodingErrorAction

/**
 * Makes lines of the bytes of a text that comes in parts: Unicode in any of its forms, else the
 * letters of western Windows. A letter or a line that is cut waits for the next part.
 */
class Words {
    private var decoder: CharsetDecoder? = null
    private var bytes = ByteArray(0)
    private var rest = ""

    fun read(part: ByteArray, end: Boolean): List<String> {
        var b = bytes + part
        val d = decoder ?: run {
            val (cs, skip) = charsetOf(b)
            b = b.copyOfRange(skip, b.size)
            cs.newDecoder().onMalformedInput(CodingErrorAction.REPLACE).onUnmappableCharacter(CodingErrorAction.REPLACE).also { decoder = it }
        }
        val from = ByteBuffer.wrap(b)
        val to = CharBuffer.allocate(b.size + 8)
        d.decode(from, to, end)
        bytes = b.copyOfRange(from.position(), b.size)
        to.flip()
        val now = rest + to
        val half = if (!end && now.endsWith('\r')) "\r" else "" // its other half may follow
        val all = now.removeSuffix(half).split("\r\n", "\n", "\r").flatMap { if (it.length > WIDE) it.chunked(WIDE) else listOf(it) }
        if (end) { rest = ""; return if (all.last().isEmpty()) all.dropLast(1) else all }
        rest = all.last() + half
        // a line without an end is shown before it has one
        if (rest.length >= WIDE) { val r = rest; rest = ""; return all.dropLast(1) + r }
        return all.dropLast(1)
    }

    companion object {
        private const val WIDE = 4000

        private fun charsetOf(b: ByteArray): Pair<Charset, Int> {
            fun starts(vararg x: Int) = b.size >= x.size && x.indices.all { b[it].toInt() and 255 == x[it] }
            return when {
                starts(0xEF, 0xBB, 0xBF) -> Charsets.UTF_8 to 3
                starts(0xFF, 0xFE) -> Charsets.UTF_16LE to 2
                starts(0xFE, 0xFF) -> Charsets.UTF_16BE to 2
                unicode(b, b.size > 1000) -> Charsets.UTF_8 to 0
                else -> Charset.forName("windows-1252") to 0
            }
        }

        /** Whether it is good UTF-8; [cut]: the last letter may be missing its end. */
        private fun unicode(b: ByteArray, cut: Boolean): Boolean = (0..if (cut) minOf(3, b.size) else 0).any { n ->
            runCatching { Charsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(b, 0, b.size - n)) }.isSuccess
        }

        /** Whether the first bytes of a file look like text. */
        fun likely(first: ByteString, cut: Boolean): Boolean {
            val b = first.toByteArray()
            if (b.isEmpty()) return false
            if (b.size > 1 && (b[0] == 0xFF.toByte() && b[1] == 0xFE.toByte() || b[0] == 0xFE.toByte() && b[1] == 0xFF.toByte())) return true
            val odd = b.count { it in 0..31 && it.toInt() !in setOf(9, 10, 12, 13, 27) }
            return odd == 0 && (unicode(b, cut) || b.count { it < 0 } < b.size * 3 / 10)
        }
    }
}
