package com.nanodesk.android

import android.media.MediaCodec
import android.media.MediaFormat
import android.os.Handler
import android.os.HandlerThread
import android.util.Log
import android.view.Surface
import java.nio.ByteBuffer
import java.util.concurrent.ArrayBlockingQueue

/**
 * 與特定 UI 元件解耦的 H.264 硬體解碼器。
 * 僅依賴 android.view.Surface，未來可直接複用於 SurfaceView、TextureView 或 VR OS 渲染表面。
 */
class H264SurfaceDecoder(private val callbacks: Callbacks) {

    interface Callbacks {
        fun onVideoSizeChanged(width: Int, height: Int)
        fun onIdrDecoded()
        fun onRequestKeyframe()
        fun onDecoderError(message: String)
    }

    companion object {
        private const val TAG = "NanoDeskDec"
        private const val MAX_QUEUE = 24
    }

    private val queue = ArrayBlockingQueue<ByteArray>(MAX_QUEUE)
    private val lock = Any()
    private var thread: HandlerThread? = null
    private var handler: Handler? = null
    private var codec: MediaCodec? = null
    @Volatile private var targetSurface: Surface? = null
    @Volatile private var released = false
    private var sps: ByteArray? = null
    private var pps: ByteArray? = null
    private var waitingIdr = true
    private var ptsUs = 0L

    fun start() {
        synchronized(lock) {
            if (released || thread != null) return
            val t = HandlerThread("NanoDesk-H264-Dec").apply { start() }
            thread = t
            handler = Handler(t.looper)
        }
    }

    fun setSurface(surface: Surface?) {
        targetSurface = surface
        val h = handler ?: return
        h.post {
            val c = codec
            if (c != null && surface != null) {
                runCatching { c.setOutputSurface(surface) }
                    .onFailure { resetInternal(requestKey = true) }
            } else if (surface == null) {
                resetInternal(requestKey = false)
            }
        }
    }

    fun reset(requestKey: Boolean = true) {
        handler?.post { resetInternal(requestKey) }
    }

    fun submitAnnexB(data: ByteArray) {
        if (released || data.isEmpty()) return
        if (!queue.offer(data)) {
            // 佇列滿載時丟棄舊的非關鍵幀並請求新 IDR 以維持低延遲
            queue.clear()
            queue.offer(data)
            waitingIdr = true
            callbacks.onRequestKeyframe()
        }
        handler?.post { drainQueue() }
    }

    fun release() {
        synchronized(lock) {
            if (released) return
            released = true
        }
        queue.clear()
        val h = handler
        val t = thread
        if (h != null && t != null) {
            h.post {
                releaseCodecOnly()
                t.quitSafely()
            }
        }
        thread = null
        handler = null
    }

    private fun resetInternal(requestKey: Boolean) {
        queue.clear()
        releaseCodecOnly()
        sps = null
        pps = null
        waitingIdr = true
        if (requestKey && !released) {
            callbacks.onRequestKeyframe()
        }
    }

    private fun releaseCodecOnly() {
        runCatching { codec?.stop() }
        runCatching { codec?.release() }
        codec = null
    }

    private fun drainQueue() {
        if (released) return
        val surface = targetSurface ?: return
        while (!released) {
            val au = queue.poll() ?: break
            processAccessUnit(au, surface)
        }
    }

    private fun processAccessUnit(au: ByteArray, surface: Surface) {
        val nalInfo = scanNalUnits(au)
        nalInfo.sps?.let { sps = it }
        nalInfo.pps?.let { pps = it }

        if (codec == null) {
            val s = sps
            val p = pps
            if (s == null || p == null || !nalInfo.hasIdr) {
                waitingIdr = true
                return
            }
            if (!configureCodec(surface, s, p)) {
                return
            }
        }

        if (waitingIdr && !nalInfo.hasIdr) {
            return
        }

        val c = codec ?: return
        try {
            val info = MediaCodec.BufferInfo()
            // 先排空輸出緩衝區，避免輸出佇列滿載導致 dequeueInputBuffer 阻塞並丟幀凍結
            while (!released) {
                val outIdx = c.dequeueOutputBuffer(info, 0)
                when {
                    outIdx >= 0 -> c.releaseOutputBuffer(outIdx, true)
                    outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                        val fmt = c.outputFormat
                        callbacks.onVideoSizeChanged(
                            fmt.getInteger(MediaFormat.KEY_WIDTH),
                            fmt.getInteger(MediaFormat.KEY_HEIGHT)
                        )
                    }
                    else -> break
                }
            }

            val inIdx = c.dequeueInputBuffer(20_000)
            if (inIdx < 0) {
                waitingIdr = true
                callbacks.onRequestKeyframe()
                return
            }
            val buf = c.getInputBuffer(inIdx)
            if (buf != null) {
                buf.clear()
                if (buf.capacity() < au.size) {
                    c.queueInputBuffer(inIdx, 0, 0, 0, 0)
                } else {
                    buf.put(au)
                    val flags = if (nalInfo.hasIdr) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0
                    ptsUs += 33_333L
                    c.queueInputBuffer(inIdx, 0, au.size, ptsUs, flags)
                    if (nalInfo.hasIdr) {
                        waitingIdr = false
                        callbacks.onIdrDecoded()
                    }
                }
            }
            while (!released) {
                val outIdx = c.dequeueOutputBuffer(info, 0)
                when {
                    outIdx >= 0 -> {
                        c.releaseOutputBuffer(outIdx, true)
                    }
                    outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                        val fmt = c.outputFormat
                        val w = fmt.getInteger(MediaFormat.KEY_WIDTH)
                        val h = fmt.getInteger(MediaFormat.KEY_HEIGHT)
                        callbacks.onVideoSizeChanged(w, h)
                    }
                    else -> break
                }
            }
        } catch (e: Exception) {
            Log.e(TAG, "Decode error: ${e.message}")
            resetInternal(requestKey = true)
            callbacks.onDecoderError(e.message ?: "decode error")
        }
    }

    private fun configureCodec(surface: Surface, spsBytes: ByteArray, ppsBytes: ByteArray): Boolean {
        return try {
            val fmt = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, 1280, 720).apply {
                setByteBuffer("csd-0", ByteBuffer.wrap(spsBytes))
                setByteBuffer("csd-1", ByteBuffer.wrap(ppsBytes))
            }
            val c = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
            c.configure(fmt, surface, null, 0)
            c.start()
            codec = c
            true
        } catch (e: Exception) {
            Log.e(TAG, "Configure decoder failed: ${e.message}")
            releaseCodecOnly()
            callbacks.onDecoderError(e.message ?: "configure failed")
            false
        }
    }

    private data class NalScan(val sps: ByteArray?, val pps: ByteArray?, val hasIdr: Boolean)

    private fun scanNalUnits(data: ByteArray): NalScan {
        var foundSps: ByteArray? = null
        var foundPps: ByteArray? = null
        var hasIdr = false

        var i = 0
        val starts = ArrayList<Int>(4)
        while (i + 3 < data.size) {
            if (data[i].toInt() == 0 && data[i + 1].toInt() == 0) {
                if (data[i + 2].toInt() == 1) {
                    starts.add(i)
                    i += 3
                    continue
                } else if (i + 4 < data.size && data[i + 2].toInt() == 0 && data[i + 3].toInt() == 1) {
                    starts.add(i)
                    i += 4
                    continue
                }
            }
            i++
        }

        for (idx in starts.indices) {
            val start = starts[idx]
            val headerLen = if (data[start + 2].toInt() == 1) 3 else 4
            val end = if (idx + 1 < starts.size) starts[idx + 1] else data.size
            if (start + headerLen >= end) continue
            val nalType = data[start + headerLen].toInt() and 0x1F
            when (nalType) {
                7 -> foundSps = data.copyOfRange(start, end)
                8 -> foundPps = data.copyOfRange(start, end)
                5 -> hasIdr = true
            }
        }
        return NalScan(foundSps, foundPps, hasIdr)
    }
}
