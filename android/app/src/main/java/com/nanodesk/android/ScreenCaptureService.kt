package com.nanodesk.android

import android.Manifest
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.graphics.PixelFormat
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.ImageReader
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.SystemClock
import android.util.DisplayMetrics
import android.util.Log
import android.view.Display
import android.view.Surface
import android.view.WindowManager
import java.nio.ByteBuffer

/**
 * 負責管理 MediaProjection Capture Session、VirtualDisplay 與 MediaCodec H.264 硬體編碼。
 * Capture Session 生命週期與 NanoDesk Remote Session 分離：網路重連不必然觸發重新擷取授權。
 * 螢幕旋轉時於 Android 14+ 優先透過 VirtualDisplay.resize() 與 setSurface() 更新，不重複建立 VirtualDisplay。
 */
class ScreenCaptureService : Service(), NanoDeskCore.Listener {

    companion object {
        const val ACTION_START = "com.nanodesk.android.action.START_CAPTURE"
        const val ACTION_STOP = "com.nanodesk.android.action.STOP_CAPTURE"
        const val EXTRA_RESULT_CODE = "result_code"
        const val EXTRA_RESULT_DATA = "result_data"

        private const val CHANNEL_ID = "nanodesk_capture"
        private const val NOTIF_ID = 1001
        private const val MAX_EDGE = 1280

        @Volatile
        var isCapturing: Boolean = false
            private set

        @Volatile
        var onCaptureStateChanged: ((Boolean, String) -> Unit)? = null
    }

    private var mediaProjection: MediaProjection? = null
    private var virtualDisplay: VirtualDisplay? = null
    private var encoder: MediaCodec? = null
    private var inputSurface: Surface? = null
    private var encoderThread: HandlerThread? = null
    private var encoderHandler: Handler? = null
    private var displayManager: DisplayManager? = null

    private var cachedCsd: ByteArray? = null
    @Volatile private var latestIdrWithCsd: ByteArray? = null
    @Volatile private var latestIdrWidth = 0
    @Volatile private var latestIdrHeight = 0
    @Volatile private var latestIdrSeq = 0L
    private val snapshotLock = Any()
    private var directScratch: ByteBuffer? = null
    private var pushedFrameCount = 0L
    private val audioController = AudioController()
    private var currentWidth = 0
    private var currentHeight = 0
    private var currentDpi = DisplayMetrics.DENSITY_DEFAULT
    private var captureStartMs = 0L

    private val projectionCallback = object : MediaProjection.Callback() {
        override fun onStop() {
            stopCapture("系統已中止螢幕擷取授權")
            stopSelf()
        }
    }

    private val displayListener = object : DisplayManager.DisplayListener {
        override fun onDisplayAdded(displayId: Int) {}
        override fun onDisplayRemoved(displayId: Int) {}
        override fun onDisplayChanged(displayId: Int) {
            if (displayId == Display.DEFAULT_DISPLAY && isCapturing) {
                encoderHandler?.post { handleDisplayChanged() }
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        createNotificationChannel()
        displayManager = getSystemService(Context.DISPLAY_SERVICE) as DisplayManager
        displayManager?.registerDisplayListener(displayListener, Handler(mainLooper))
        NanoDeskCore.addListener(this)
        NanoDeskCore.setSnapshotHandler(object : NanoDeskCore.SnapshotHandler {
            override fun captureLatestBgra(): ByteArray? = captureLatestBgraSnapshot()
        })
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP -> {
                stopCapture("使用者停止螢幕擷取")
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_START -> {
                val resultCode = intent.getIntExtra(EXTRA_RESULT_CODE, Activity.RESULT_CANCELED)
                @Suppress("DEPRECATION")
                val data: Intent? = intent.getParcelableExtra(EXTRA_RESULT_DATA)
                if (resultCode != Activity.RESULT_OK || data == null) {
                    stopCapture("螢幕擷取授權無效")
                    stopSelf()
                    return START_NOT_STICKY
                }
                startForegroundWithType()
                startCapture(resultCode, data)
            }
        }
        return START_NOT_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        NanoDeskCore.setSnapshotHandler(null)
        NanoDeskCore.removeListener(this)
        displayManager?.unregisterDisplayListener(displayListener)
        stopCapture("服務已結束")
        super.onDestroy()
    }

    override fun onKeyframeRequested() {
        encoderHandler?.post {
            runCatching {
                val params = Bundle().apply {
                    putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0)
                }
                encoder?.setParameters(params)
            }
        }
    }

    private fun createNotificationChannel() {
        val nm = getSystemService(NotificationManager::class.java)
        val ch = NotificationChannel(
            CHANNEL_ID,
            "NanoDesk 螢幕分享",
            NotificationManager.IMPORTANCE_LOW
        ).apply {
            description = "顯示遠端螢幕擷取狀態與快速停止按鈕"
        }
        nm.createNotificationChannel(ch)
    }

    private fun buildNotification(statusText: String): Notification {
        val stopIntent = Intent(this, ScreenCaptureService::class.java).apply { action = ACTION_STOP }
        val stopPi = PendingIntent.getService(
            this, 0, stopIntent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val openIntent = Intent(this, MainActivity::class.java)
        val openPi = PendingIntent.getActivity(
            this, 1, openIntent, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        return Notification.Builder(this, CHANNEL_ID)
            .setContentTitle("NanoDesk 遠端畫面傳輸中")
            .setContentText(statusText)
            .setSmallIcon(android.R.drawable.presence_video_online)
            .setContentIntent(openPi)
            .addAction(Notification.Action.Builder(null, "停止分享", stopPi).build())
            .setOngoing(true)
            .build()
    }

    private fun startForegroundWithType() {
        val notif = buildNotification("準備擷取螢幕...")
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIF_ID, notif, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION)
        } else {
            startForeground(NOTIF_ID, notif)
        }
    }

    private fun queryScaledDisplaySize(): Triple<Int, Int, Int> {
        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val metrics = DisplayMetrics()
        @Suppress("DEPRECATION")
        wm.defaultDisplay.getRealMetrics(metrics)
        var w = metrics.widthPixels
        var h = metrics.heightPixels
        val maxSide = maxOf(w, h)
        if (maxSide > MAX_EDGE) {
            val scale = MAX_EDGE.toFloat() / maxSide.toFloat()
            w = (w * scale).toInt()
            h = (h * scale).toInt()
        }
        w = (w and 1.inv()).coerceAtLeast(16)
        h = (h and 1.inv()).coerceAtLeast(16)
        return Triple(w, h, metrics.densityDpi)
    }

    private fun startCapture(resultCode: Int, data: Intent) {
        stopCaptureInternal()
        val mgr = getSystemService(Context.MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
        val proj = mgr.getMediaProjection(resultCode, data) ?: run {
            stopCapture("無法取得 MediaProjection")
            stopSelf()
            return
        }
        mediaProjection = proj

        val thread = HandlerThread("NanoDesk-H264-Enc").apply { start() }
        encoderThread = thread
        val handler = Handler(thread.looper)
        encoderHandler = handler

        proj.registerCallback(projectionCallback, handler)

        val (w, h, dpi) = queryScaledDisplaySize()
        currentWidth = w
        currentHeight = h
        currentDpi = dpi
        captureStartMs = SystemClock.elapsedRealtime()
        NanoDeskCore.setHostResolution(w, h)

        handler.post {
            runCatching {
                val surface = createAndStartEncoder(w, h)
                virtualDisplay = proj.createVirtualDisplay(
                    "NanoDesk-Display",
                    w, h, dpi,
                    DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,
                    surface, null, handler
                )
                isCapturing = true
                val audioOk = if (AudioController.isPlaybackCaptureSupported() &&
                    checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
                ) {
                    audioController.startCapture(proj)
                } else {
                    NanoDeskCore.setAudioCaptureEnabled(false)
                    false
                }
                getSystemService(NotificationManager::class.java)
                    .notify(NOTIF_ID, buildNotification("正在串流 ${w}x${h} H.264" + if (audioOk) " + 音訊" else ""))
                onCaptureStateChanged?.invoke(true, "擷取中 (${w}x${h})")
            }.onFailure { err ->
                stopCapture("編碼器啟動失敗: ${err.message}")
                stopSelf()
            }
        }
    }

    private fun handleDisplayChanged() {
        val (w, h, dpi) = queryScaledDisplaySize()
        if (w == currentWidth && h == currentHeight) return
        currentWidth = w
        currentHeight = h
        currentDpi = dpi
        NanoDeskCore.setHostResolution(w, h)

        runCatching {
            virtualDisplay?.setSurface(null)
            releaseEncoderOnly()
            val newSurface = createAndStartEncoder(w, h)
            virtualDisplay?.resize(w, h, dpi)
            virtualDisplay?.setSurface(newSurface)
            getSystemService(NotificationManager::class.java)
                .notify(NOTIF_ID, buildNotification("正在串流 ${w}x${h} H.264"))
            onCaptureStateChanged?.invoke(true, "擷取中 (${w}x${h})")
        }.onFailure { err ->
            stopCapture("旋轉重建編碼器失敗: ${err.message}")
            stopSelf()
        }
    }

    private fun createAndStartEncoder(w: Int, h: Int): Surface {
        cachedCsd = null
        val fmt = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, w, h).apply {
            setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
            setInteger(MediaFormat.KEY_BIT_RATE, 2_500_000)
            setInteger(MediaFormat.KEY_FRAME_RATE, 30)
            setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2)
        }
        val codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
        codec.setCallback(object : MediaCodec.Callback() {
            override fun onInputBufferAvailable(mc: MediaCodec, index: Int) {}
            override fun onOutputFormatChanged(mc: MediaCodec, format: MediaFormat) {}
            override fun onError(mc: MediaCodec, e: MediaCodec.CodecException) {
                stopCapture("MediaCodec 錯誤: ${e.message}")
                stopSelf()
            }
            override fun onOutputBufferAvailable(mc: MediaCodec, index: Int, info: MediaCodec.BufferInfo) {
                try {
                    val buf = mc.getOutputBuffer(index)
                    if (buf != null && info.size > 0) {
                        handleEncodedBuffer(buf, info)
                    }
                } finally {
                    runCatching { mc.releaseOutputBuffer(index, false) }
                }
            }
        }, encoderHandler)
        codec.configure(fmt, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
        val surface = codec.createInputSurface()
        codec.start()
        encoder = codec
        inputSurface = surface
        return surface
    }

    private fun handleEncodedBuffer(buf: ByteBuffer, info: MediaCodec.BufferInfo) {
        if ((info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0) {
            val csd = ByteArray(info.size)
            buf.position(info.offset)
            buf.get(csd, 0, info.size)
            cachedCsd = csd
            return
        }
        val isKey = (info.flags and MediaCodec.BUFFER_FLAG_KEY_FRAME) != 0
        val ptsMs = (SystemClock.elapsedRealtime() - captureStartMs).coerceAtLeast(0L)
        val csd = cachedCsd
        if (isKey && csd != null) {
            // 將 SPS/PPS (CSD) 置於每個 IDR 幀前，確保新連線或斷線恢復端可立即解碼
            val total = csd.size + info.size
            var scratch = directScratch
            if (scratch == null || scratch.capacity() < total) {
                scratch = ByteBuffer.allocateDirect(maxOf(total, 256 * 1024))
                directScratch = scratch
            }
            scratch.clear()
            scratch.put(csd)
            buf.position(info.offset)
            buf.limit(info.offset + info.size)
            scratch.put(buf)
            // 僅複製一份最新 IDR (含 CSD) 供 MCP capture 按需單幀解碼，不影響串流
            val snap = ByteArray(total)
            scratch.position(0)
            scratch.get(snap, 0, total)
            latestIdrWithCsd = snap
            latestIdrWidth = currentWidth
            latestIdrHeight = currentHeight
            latestIdrSeq++
            val rc = NanoDeskCore.pushEncodedH264Frame(scratch, 0, total, true, ptsMs)
            pushedFrameCount++
            if (pushedFrameCount <= 3 || pushedFrameCount % 30 == 0L) {
                Log.i("NanoDeskCapture", "Pushed IDR #$pushedFrameCount bytes=$total rc=$rc")
            }
            return
        }
        if (buf.isDirect) {
            val rc = NanoDeskCore.pushEncodedH264Frame(buf, info.offset, info.size, isKey, ptsMs)
            pushedFrameCount++
            if (pushedFrameCount <= 3 || pushedFrameCount % 30 == 0L) {
                Log.i("NanoDeskCapture", "Pushed P-frame #$pushedFrameCount bytes=${info.size} rc=$rc")
            }
        } else {
            var scratch = directScratch
            if (scratch == null || scratch.capacity() < info.size) {
                scratch = ByteBuffer.allocateDirect(maxOf(info.size, 256 * 1024))
                directScratch = scratch
            }
            scratch.clear()
            buf.position(info.offset)
            buf.limit(info.offset + info.size)
            scratch.put(buf)
            NanoDeskCore.pushEncodedH264Frame(scratch, 0, info.size, isKey, ptsMs)
        }
    }

    private fun releaseEncoderOnly() {
        runCatching { encoder?.stop() }
        runCatching { encoder?.release() }
        encoder = null
        runCatching { inputSurface?.release() }
        inputSurface = null
    }

    private fun stopCaptureInternal() {
        isCapturing = false
        audioController.stopCapture()
        releaseEncoderOnly()
        runCatching { virtualDisplay?.release() }
        virtualDisplay = null
        runCatching { mediaProjection?.unregisterCallback(projectionCallback) }
        runCatching { mediaProjection?.stop() }
        mediaProjection = null
        encoderThread?.quitSafely()
        encoderThread = null
        encoderHandler = null
    }

    private fun stopCapture(reason: String) {
        latestIdrWithCsd = null
        stopCaptureInternal()
        onCaptureStateChanged?.invoke(false, reason)
    }

    /**
     * 僅於 MCP 呼叫 capture 時按需解碼最新 IDR 幀，輸出格式為 [width(4B LE), height(4B LE), BGRA...]。
     * 不會重建 VirtualDisplay，未使用時零解碼負擔。
     */
    private fun captureLatestBgraSnapshot(): ByteArray? {
        Log.i("NanoDeskCapture", "captureLatestBgraSnapshot isCapturing=$isCapturing hasIdr=${latestIdrWithCsd != null} w=$latestIdrWidth h=$latestIdrHeight")
        if (!isCapturing) return null
        // 主動請求一張新的同步幀以確保操作後的 MCP capture 時效性
        val prevSeq = latestIdrSeq
        onKeyframeRequested()
        val syncDeadline = SystemClock.uptimeMillis() + 280L
        while (SystemClock.uptimeMillis() < syncDeadline && latestIdrSeq == prevSeq && isCapturing) {
            SystemClock.sleep(15)
        }
        val idr = latestIdrWithCsd
        val w = latestIdrWidth
        val h = latestIdrHeight
        if (idr == null || w <= 0 || h <= 0) return null

        synchronized(snapshotLock) {
            var dec: MediaCodec? = null
            return runCatching {
                dec = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
                val fmt = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, w, h)
                dec!!.configure(fmt, null, null, 0)
                dec!!.start()

                val deadline = SystemClock.uptimeMillis() + 1500L
                var sentInput = false
                var sentEos = false
                val info = MediaCodec.BufferInfo()
                var outBytes: ByteArray? = null
                while (SystemClock.uptimeMillis() < deadline && outBytes == null) {
                    if (!sentInput) {
                        val inIdx = dec!!.dequeueInputBuffer(50_000L)
                        if (inIdx >= 0) {
                            val inBuf = dec!!.getInputBuffer(inIdx)!!
                            inBuf.clear()
                            inBuf.put(idr)
                            dec!!.queueInputBuffer(inIdx, 0, idr.size, 0L, MediaCodec.BUFFER_FLAG_KEY_FRAME)
                            sentInput = true
                        }
                    } else if (!sentEos) {
                        val endIdx = dec!!.dequeueInputBuffer(20_000L)
                        if (endIdx >= 0) {
                            dec!!.queueInputBuffer(endIdx, 0, 0, 0L, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                            sentEos = true
                        }
                    }
                    val outIdx = dec!!.dequeueOutputBuffer(info, 50_000L)
                    if (outIdx >= 0) {
                        if (info.size > 0) {
                            val img = runCatching { dec!!.getOutputImage(outIdx) }.getOrNull()
                            if (img != null) {
                                outBytes = yuvImageToBgraWithHeader(img, w, h)
                                img.close()
                            }
                        }
                        dec!!.releaseOutputBuffer(outIdx, false)
                    } else if (outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                        Log.i("NanoDeskCapture", "Snapshot decoder format: ${dec!!.outputFormat}")
                    }
                }
                if (outBytes == null) {
                    Log.w("NanoDeskCapture", "Snapshot decoder timeout without image (w=$w h=$h idrLen=${idr.size})")
                }
                outBytes
            }.onFailure { err ->
                Log.e("NanoDeskCapture", "Snapshot capture failed", err)
            }.getOrNull().also {
                runCatching { dec?.stop() }
                runCatching { dec?.release() }
            }
        }
    }

    private fun yuvImageToBgraWithHeader(image: android.media.Image, targetW: Int, targetH: Int): ByteArray? {
        val planes = image.planes
        if (planes.size < 3) return null
        val w = minOf(targetW, image.width)
        val h = minOf(targetH, image.height)
        val yBuf = planes[0].buffer
        val uBuf = planes[1].buffer
        val vBuf = planes[2].buffer
        val yRowStride = planes[0].rowStride
        val yPixelStride = planes[0].pixelStride
        val uRowStride = planes[1].rowStride
        val uPixelStride = planes[1].pixelStride
        val vRowStride = planes[2].rowStride
        val vPixelStride = planes[2].pixelStride
        val yLimit = yBuf.limit()
        val uLimit = uBuf.limit()
        val vLimit = vBuf.limit()

        val out = ByteArray(8 + w * h * 4)
        out[0] = (w and 0xFF).toByte()
        out[1] = ((w shr 8) and 0xFF).toByte()
        out[2] = ((w shr 16) and 0xFF).toByte()
        out[3] = ((w shr 24) and 0xFF).toByte()
        out[4] = (h and 0xFF).toByte()
        out[5] = ((h shr 8) and 0xFF).toByte()
        out[6] = ((h shr 16) and 0xFF).toByte()
        out[7] = ((h shr 24) and 0xFF).toByte()

        var dst = 8
        for (y in 0 until h) {
            val yRow = y * yRowStride
            val uvRowU = (y shr 1) * uRowStride
            val uvRowV = (y shr 1) * vRowStride
            for (x in 0 until w) {
                val yIdx = yRow + x * yPixelStride
                val uIdx = uvRowU + (x shr 1) * uPixelStride
                val vIdx = uvRowV + (x shr 1) * vPixelStride
                val yVal = if (yIdx < yLimit) (yBuf.get(yIdx).toInt() and 0xFF) else 0
                val uVal = if (uIdx < uLimit) ((uBuf.get(uIdx).toInt() and 0xFF) - 128) else 0
                val vVal = if (vIdx < vLimit) ((vBuf.get(vIdx).toInt() and 0xFF) - 128) else 0

                val c = (yVal - 16).coerceAtLeast(0)
                val r = ((298 * c + 409 * vVal + 128) shr 8).coerceIn(0, 255)
                val g = ((298 * c - 100 * uVal - 208 * vVal + 128) shr 8).coerceIn(0, 255)
                val b = ((298 * c + 516 * uVal + 128) shr 8).coerceIn(0, 255)

                out[dst] = b.toByte()
                out[dst + 1] = g.toByte()
                out[dst + 2] = r.toByte()
                out[dst + 3] = 0xFF.toByte()
                dst += 4
            }
        }
        return out
    }
}
