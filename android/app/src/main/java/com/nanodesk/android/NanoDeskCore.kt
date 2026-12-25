package com.nanodesk.android

import android.os.Handler
import android.os.Looper
import java.nio.ByteBuffer
import java.util.concurrent.CopyOnWriteArrayList

/**
 * NanoDesk Go Core 的 JNI 橋接單例。
 * 所有回呼皆由 Go 背景執行緒透過 JNI 進入，並統一分派至主執行緒或指定監聽器。
 */
object NanoDeskCore {
    init {
        System.loadLibrary("nanodesk_core")
        System.loadLibrary("nanodesk_jni")
    }

    interface Listener {
        fun onEvent(kind: String, session: String, text: String) {}
        fun onKeyframeRequested() {}
        fun onVideoFrame(sid: String, data: ByteArray) {}
        fun onControlMessage(sid: String, json: String) {}
        fun onAudioPCM(pcm: ShortArray) {}
    }

    interface InputHandler {
        fun handleInput(kind: Int, argA: Int, argB: Int, fx: Double, fy: Double, text: String): Int
    }

    interface SnapshotHandler {
        fun captureLatestBgra(): ByteArray?
    }

    interface ClipboardHandler {
        fun readText(): String?
        fun writeText(text: String): Boolean
    }

    private val mainHandler = Handler(Looper.getMainLooper())
    private val listeners = CopyOnWriteArrayList<Listener>()
    @Volatile private var inputHandler: InputHandler? = null
    @Volatile private var snapshotHandler: SnapshotHandler? = null
    @Volatile private var clipboardHandler: ClipboardHandler? = null
    @Volatile private var callbacksRegistered = false

    private val callbackBridge = object {
        @Suppress("unused")
        fun onCoreEvent(kind: String, session: String, text: String) {
            mainHandler.post {
                for (l in listeners) l.onEvent(kind, session, text)
            }
        }

        @Suppress("unused")
        fun onVideoFrame(sid: String, data: ByteArray) {
            for (l in listeners) l.onVideoFrame(sid, data)
        }

        @Suppress("unused")
        fun onControlMessage(sid: String, json: String) {
            mainHandler.post {
                for (l in listeners) l.onControlMessage(sid, json)
            }
        }

        @Suppress("unused")
        fun onKeyframeRequested() {
            for (l in listeners) l.onKeyframeRequested()
        }

        @Suppress("unused")
        fun onAudioPCM(pcm: ShortArray) {
            for (l in listeners) l.onAudioPCM(pcm)
        }

        @Suppress("unused")
        fun onInputEvent(kind: Int, argA: Int, argB: Int, fx: Double, fy: Double, text: String): Int {
            val handler = inputHandler ?: return -95
            return handler.handleInput(kind, argA, argB, fx, fy, text)
        }

        @Suppress("unused")
        fun onSnapshotRequested(): ByteArray? {
            return snapshotHandler?.captureLatestBgra()
        }

        @Suppress("unused")
        fun onClipboardRead(): String? {
            return clipboardHandler?.readText()
        }

        @Suppress("unused")
        fun onClipboardWrite(text: String): Int {
            val h = clipboardHandler ?: return -95
            return if (h.writeText(text)) 0 else -5
        }
    }

    fun setInputHandler(handler: InputHandler?) {
        inputHandler = handler
    }

    fun setSnapshotHandler(handler: SnapshotHandler?) {
        snapshotHandler = handler
    }

    fun setClipboardHandler(handler: ClipboardHandler?) {
        clipboardHandler = handler
    }

    fun addListener(l: Listener) {
        listeners.addIfAbsent(l)
    }

    fun removeListener(l: Listener) {
        listeners.remove(l)
    }

    @Synchronized
    fun ensureCallbacks() {
        if (!callbacksRegistered) {
            nativeRegisterCallbacks(callbackBridge)
            callbacksRegistered = true
        }
    }

    fun version(): Int = nativeVersion()

    fun init(serverUrl: String, caPem: String, accessKey: String, privKey: ByteArray?): Int {
        ensureCallbacks()
        return nativeInit(serverUrl, caPem, accessKey, privKey)
    }

    fun getPrivateKey(): ByteArray? = nativeGetPrivateKey()
    fun start(): Int = nativeStart()
    fun reconnect(): Int = nativeReconnect()
    fun stop(): Int = nativeStop()
    fun shutdown(): Int {
        val rc = nativeShutdown()
        callbacksRegistered = false
        return rc
    }
    fun getState(): Int = nativeGetState()
    fun approveSession(sid: String, reqId: String, role: Int): Int = nativeApproveSession(sid, reqId, role)
    fun connect(targetId: String): Int = nativeConnect(targetId)
    fun disconnect(sid: String): Int = nativeDisconnect(sid)
    fun sendControl(sid: String, json: String): Int = nativeSendControl(sid, json)
    fun videoFeedback(sid: String, session: Long, epoch: Long, decoded: Boolean): Int =
        nativeVideoFeedback(sid, session, epoch, if (decoded) 1 else 0)
    fun setHostResolution(w: Int, h: Int): Int = nativeSetHostResolution(w, h)
    fun pushEncodedH264Frame(directBuffer: ByteBuffer, offset: Int, length: Int, isKey: Boolean, timestampMs: Long): Int =
        nativePushEncodedH264Frame(directBuffer, offset, length, if (isKey) 1 else 0, timestampMs)
    fun setReceiveDir(dir: String): Int = nativeSetReceiveDir(dir)
    fun setAudioEnabled(sid: String, enabled: Boolean): Int = nativeSetAudioEnabled(sid, if (enabled) 1 else 0)
    fun setAudioCaptureEnabled(enabled: Boolean): Int = nativeSetAudioCaptureEnabled(if (enabled) 1 else 0)
    fun pushAudioPCM(pcm: ShortArray, count: Int): Int = nativePushAudioPCM(pcm, count)
    fun sendFile(sid: String, path: String): Int = nativeSendFile(sid, path)
    fun cancelFiles(sid: String): Int = nativeCancelFiles(sid)
    fun setHostPasswords(viewPwd: String, stdPwd: String, adminPwd: String): Int =
        nativeSetHostPasswords(viewPwd, stdPwd, adminPwd)
    fun sendChat(sid: String, msg: String): Int = nativeSendChat(sid, msg)
    fun getInboundSessionsJson(): String = nativeGetInboundSessionsJson()
    fun getVideoDiagnosticsJson(sid: String): String = nativeGetVideoDiagnosticsJson(sid)
    fun parseProfileJson(raw: String): String? = nativeParseProfileJson(raw)
    fun exportProfileJson(server: String, caPem: String, accessKey: String): String? =
        nativeExportProfileJson(server, caPem, accessKey)
    fun summarizeCaPem(caPem: String): String? = nativeSummarizeCaPem(caPem)
    fun lastError(): String = nativeLastError()
    fun notifyClipboardChanged() = nativeNotifyClipboardChanged()
    fun setClipboardCapabilities(autoWatch: Boolean) = nativeSetClipboardCapabilities(if (autoWatch) 1 else 0)
    fun clipAttach(sid: String, allowed: Boolean): Int = nativeClipAttach(sid, if (allowed) 1 else 0)
    fun clipSetAuto(sid: String, enabled: Boolean, allowed: Boolean): Int =
        nativeClipSetAuto(sid, if (enabled) 1 else 0, if (allowed) 1 else 0)
    fun clipManualPush(sid: String, paste: Boolean): Int = nativeClipManualPush(sid, if (paste) 1 else 0)
    fun clipPull(sid: String): Int = nativeClipPull(sid)
    fun clipHandle(sid: String, json: String): Int = nativeClipHandle(sid, json)
    fun clipDetach(sid: String) = nativeClipDetach(sid)

    private external fun nativeVersion(): Int
    private external fun nativeRegisterCallbacks(cb: Any?)
    private external fun nativeInit(serverUrl: String, caPem: String, accessKey: String, privKey: ByteArray?): Int
    private external fun nativeGetPrivateKey(): ByteArray?
    private external fun nativeStart(): Int
    private external fun nativeReconnect(): Int
    private external fun nativeStop(): Int
    private external fun nativeShutdown(): Int
    private external fun nativeGetState(): Int
    private external fun nativeApproveSession(sid: String, reqId: String, role: Int): Int
    private external fun nativeConnect(targetId: String): Int
    private external fun nativeDisconnect(sid: String): Int
    private external fun nativeSendControl(sid: String, json: String): Int
    private external fun nativeVideoFeedback(sid: String, session: Long, epoch: Long, decoded: Int): Int
    private external fun nativeSetHostResolution(w: Int, h: Int): Int
    private external fun nativePushEncodedH264Frame(directBuffer: ByteBuffer, offset: Int, length: Int, isKey: Int, timestampMs: Long): Int
    private external fun nativeSetReceiveDir(dir: String): Int
    private external fun nativeSetAudioEnabled(sid: String, enabled: Int): Int
    private external fun nativeSetAudioCaptureEnabled(enabled: Int): Int
    private external fun nativePushAudioPCM(pcm: ShortArray, count: Int): Int
    private external fun nativeSendFile(sid: String, path: String): Int
    private external fun nativeCancelFiles(sid: String): Int
    private external fun nativeSetHostPasswords(viewPwd: String, stdPwd: String, adminPwd: String): Int
    private external fun nativeSendChat(sid: String, msg: String): Int
    private external fun nativeGetInboundSessionsJson(): String
    private external fun nativeGetVideoDiagnosticsJson(sid: String): String
    private external fun nativeParseProfileJson(raw: String): String?
    private external fun nativeExportProfileJson(server: String, caPem: String, accessKey: String): String?
    private external fun nativeSummarizeCaPem(caPem: String): String?
    private external fun nativeLastError(): String
    private external fun nativeNotifyClipboardChanged()
    private external fun nativeSetClipboardCapabilities(autoWatch: Int)
    private external fun nativeClipAttach(sid: String, allowed: Int): Int
    private external fun nativeClipSetAuto(sid: String, enabled: Int, allowed: Int): Int
    private external fun nativeClipManualPush(sid: String, paste: Int): Int
    private external fun nativeClipPull(sid: String): Int
    private external fun nativeClipHandle(sid: String, json: String): Int
    private external fun nativeClipDetach(sid: String)
}
