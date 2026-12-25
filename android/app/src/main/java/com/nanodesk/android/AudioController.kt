package com.nanodesk.android

import android.annotation.SuppressLint
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioPlaybackCaptureConfiguration
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.projection.MediaProjection
import android.os.Build
import android.util.Log

/**
 * Android 原生音訊控制器：
 * - 播放端（控制端）：使用 AudioTrack（API 26+ 皆支援），24kHz 立體聲 16-bit PCM。
 * - 擷取端（被控端）：僅 API 29+ 支援 AudioPlaybackCapture；API 26–28 明確回報不支援，不使用假成功。
 */
class AudioController {

    companion object {
        private const val TAG = "NanoDeskAudio"
        private const val SAMPLE_RATE = 24000
        private const val FRAME_SHORTS = 480 * 2 // 20ms 立體聲 (960 int16)

        fun isPlaybackCaptureSupported(): Boolean = Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q
    }

    private var track: AudioTrack? = null
    private var recorder: AudioRecord? = null
    private var captureThread: Thread? = null
    @Volatile private var capturing = false
    private var playbackPackets = 0L

    @Synchronized
    fun startPlayback() {
        if (track != null) return
        val minBuf = AudioTrack.getMinBufferSize(
            SAMPLE_RATE,
            AudioFormat.CHANNEL_OUT_STEREO,
            AudioFormat.ENCODING_PCM_16BIT
        ).coerceAtLeast(FRAME_SHORTS * 2 * 4)

        track = AudioTrack.Builder()
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_MEDIA)
                    .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
                    .build()
            )
            .setAudioFormat(
                AudioFormat.Builder()
                    .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                    .setSampleRate(SAMPLE_RATE)
                    .setChannelMask(AudioFormat.CHANNEL_OUT_STEREO)
                    .build()
            )
            .setBufferSizeInBytes(minBuf)
            .setTransferMode(AudioTrack.MODE_STREAM)
            .build().apply { play() }
    }

    fun writePlaybackPCM(pcm: ShortArray) {
        val t = track ?: return
        if (t.playState != AudioTrack.PLAYSTATE_PLAYING) {
            runCatching { t.play() }
        }
        val written = t.write(pcm, 0, pcm.size, AudioTrack.WRITE_BLOCKING)
        playbackPackets++
        if (playbackPackets == 1L || playbackPackets % 100L == 0L) {
            var peak = 0
            for (s in pcm) {
                val a = kotlin.math.abs(s.toInt())
                if (a > peak) peak = a
            }
            Log.i(TAG, "AudioTrack write pkt#$playbackPackets samples=${pcm.size} written=$written peak=$peak state=${t.playState}")
        }
        if (written == AudioTrack.ERROR_DEAD_OBJECT) {
            Log.w(TAG, "AudioTrack dead, restarting playback")
            stopPlayback()
            startPlayback()
        }
    }

    @Synchronized
    fun stopPlayback() {
        runCatching { track?.stop() }
        runCatching { track?.release() }
        track = null
    }

    @SuppressLint("MissingPermission")
    @Synchronized
    fun startCapture(projection: MediaProjection): Boolean {
        if (!isPlaybackCaptureSupported()) {
            Log.w(TAG, "AudioPlaybackCapture unsupported on API ${Build.VERSION.SDK_INT} (requires API 29+)")
            NanoDeskCore.setAudioCaptureEnabled(false)
            return false
        }
        if (capturing) return true

        return runCatching {
            val config = AudioPlaybackCaptureConfiguration.Builder(projection)
                .addMatchingUsage(AudioAttributes.USAGE_MEDIA)
                .addMatchingUsage(AudioAttributes.USAGE_GAME)
                .addMatchingUsage(AudioAttributes.USAGE_UNKNOWN)
                .build()

            val format = AudioFormat.Builder()
                .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                .setSampleRate(SAMPLE_RATE)
                .setChannelMask(AudioFormat.CHANNEL_IN_STEREO)
                .build()

            val minBuf = AudioRecord.getMinBufferSize(
                SAMPLE_RATE,
                AudioFormat.CHANNEL_IN_STEREO,
                AudioFormat.ENCODING_PCM_16BIT
            ).coerceAtLeast(FRAME_SHORTS * 2 * 4)

            val rec = AudioRecord.Builder()
                .setAudioFormat(format)
                .setBufferSizeInBytes(minBuf)
                .setAudioPlaybackCaptureConfig(config)
                .build()

            if (rec.state != AudioRecord.STATE_INITIALIZED) {
                rec.release()
                NanoDeskCore.setAudioCaptureEnabled(false)
                return false
            }

            NanoDeskCore.setAudioCaptureEnabled(true)
            rec.startRecording()
            recorder = rec
            capturing = true

            captureThread = Thread({
                val buf = ShortArray(FRAME_SHORTS)
                while (capturing) {
                    val n = rec.read(buf, 0, buf.size, AudioRecord.READ_BLOCKING)
                    if (n > 0) {
                        NanoDeskCore.pushAudioPCM(buf, n)
                    } else if (n < 0) {
                        break
                    }
                }
            }, "NanoDesk-Audio-Cap").apply { start() }
            true
        }.getOrElse { err ->
            Log.e(TAG, "AudioPlaybackCapture failed: ${err.message}")
            stopCapture()
            false
        }
    }

    @Synchronized
    fun stopCapture() {
        capturing = false
        NanoDeskCore.setAudioCaptureEnabled(false)
        runCatching { recorder?.stop() }
        runCatching { recorder?.release() }
        recorder = null
        captureThread?.join(300)
        captureThread = null
    }
}
