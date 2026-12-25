package com.nanodesk.android

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Context
import android.graphics.Path
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.DisplayMetrics
import android.util.Log
import android.view.WindowManager
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo

/**
 * NanoDesk 遠端控制無障礙服務（API 26+）。
 * 透過 API 26 GestureDescription.StrokeDescription 與 continueStroke() 實作連續拖曳，
 * 並即時依螢幕旋轉與實際解析度將正規化座標 [0.0, 1.0] 映射至實體像素。
 */
class NanoDeskAccessibilityService : AccessibilityService(), NanoDeskCore.InputHandler {

    companion object {
        private const val TAG = "NanoDeskA11y"
        private const val INPUT_MOVE = 1
        private const val INPUT_BUTTON = 2
        private const val INPUT_WHEEL = 3
        private const val INPUT_KEY = 4
        private const val INPUT_TEXT = 5
        private const val INPUT_RELEASE_ALL = 6
        private const val INPUT_APP_CMD = 7

        private const val STROKE_STEP_MS = 35L
        private const val TAP_HOLD_THRESHOLD_MS = 260L
        private const val TAP_DURATION_MS = 45L
        private const val DRAG_SLOP_PX = 8f
        private const val LONG_PRESS_MS = 550L

        @Volatile
        var isConnected: Boolean = false
            private set

        @Volatile
        var onStatusChanged: ((Boolean) -> Unit)? = null
    }

    private val handler = Handler(Looper.getMainLooper())
    private val stateLock = Any()

    private var lastX = 540f
    private var lastY = 1200f
    private var downX = 540f
    private var downY = 1200f
    private var leftDown = false
    private var holdStarted = false
    private var activeStroke: GestureDescription.StrokeDescription? = null
    private var strokeInFlight = false
    private var pendingMove = false
    private var pendingRelease = false
    private var altHeld = false
    private var ctrlHeld = false
    private var shiftHeld = false
    private val holdStartRunnable = Runnable { beginHoldStroke() }

    override fun onServiceConnected() {
        super.onServiceConnected()
        isConnected = true
        NanoDeskCore.setInputHandler(this)
        onStatusChanged?.invoke(true)
        Log.i(TAG, "AccessibilityService connected")
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent?) {}

    override fun onInterrupt() {
        cleanupActiveInput("onInterrupt")
    }

    override fun onUnbind(intent: android.content.Intent?): Boolean {
        isConnected = false
        NanoDeskCore.setInputHandler(null)
        cleanupActiveInput("onUnbind")
        onStatusChanged?.invoke(false)
        return super.onUnbind(intent)
    }

    override fun onDestroy() {
        isConnected = false
        NanoDeskCore.setInputHandler(null)
        cleanupActiveInput("onDestroy")
        onStatusChanged?.invoke(false)
        super.onDestroy()
    }

    private fun screenBounds(): Pair<Float, Float> {
        val wm = getSystemService(Context.WINDOW_SERVICE) as WindowManager
        val m = DisplayMetrics()
        @Suppress("DEPRECATION")
        wm.defaultDisplay.getRealMetrics(m)
        return m.widthPixels.toFloat().coerceAtLeast(1f) to m.heightPixels.toFloat().coerceAtLeast(1f)
    }

    override fun handleInput(kind: Int, argA: Int, argB: Int, fx: Double, fy: Double, text: String): Int {
        if (!isConnected) return -95
        handler.post {
            when (kind) {
                INPUT_MOVE -> onMove(fx, fy)
                INPUT_BUTTON -> onButton(argA, argB != 0)
                INPUT_WHEEL -> onWheel(argA, argB)
                INPUT_KEY -> onKey(argA, argB != 0)
                INPUT_TEXT -> onTypeText(text)
                INPUT_RELEASE_ALL -> cleanupActiveInput("release_all")
                INPUT_APP_CMD -> onAppCommand(argA)
            }
        }
        return 0
    }

    private fun onMove(fx: Double, fy: Double) {
        val (w, h) = screenBounds()
        val nx = (fx.coerceIn(0.0, 1.0) * (w - 1f)).toFloat()
        val ny = (fy.coerceIn(0.0, 1.0) * (h - 1f)).toFloat()

        synchronized(stateLock) {
            if (!leftDown) {
                lastX = nx
                lastY = ny
                return
            }
            if (!holdStarted) {
                val dist = kotlin.math.hypot((nx - downX).toDouble(), (ny - downY).toDouble())
                if (dist >= DRAG_SLOP_PX) {
                    handler.removeCallbacks(holdStartRunnable)
                    holdStarted = true
                    val prevX = downX
                    val prevY = downY
                    lastX = nx
                    lastY = ny
                    startContinuousDragLocked(prevX, prevY, nx, ny)
                } else {
                    lastX = nx
                    lastY = ny
                }
                return
            }
            if (nx == lastX && ny == lastY) return
            if (strokeInFlight) {
                lastX = nx
                lastY = ny
                pendingMove = true
                return
            }
            val prevX = lastX
            val prevY = lastY
            lastX = nx
            lastY = ny
            continueActiveStrokeLocked(prevX, prevY, nx, ny, true)
        }
    }

    private fun onButton(button: Int, down: Boolean) {
        if (button == 2) {
            // 右鍵放開時模擬長按選單
            if (!down) {
                val x: Float
                val y: Float
                synchronized(stateLock) {
                    x = lastX
                    y = lastY
                }
                val p = Path().apply { moveTo(x, y); lineTo(x, y) }
                val stroke = GestureDescription.StrokeDescription(p, 0L, LONG_PRESS_MS, false)
                dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
            }
            return
        }
        if (button != 0) return

        synchronized(stateLock) {
            if (down) {
                if (leftDown) return
                leftDown = true
                holdStarted = false
                pendingRelease = false
                pendingMove = false
                downX = lastX
                downY = lastY
                // 延遲 TAP_HOLD_THRESHOLD_MS 再啟動 continueStroke，使快速點擊可直接送出乾淨短按
                handler.removeCallbacks(holdStartRunnable)
                handler.postDelayed(holdStartRunnable, TAP_HOLD_THRESHOLD_MS)
            } else {
                if (!leftDown) return
                leftDown = false
                handler.removeCallbacks(holdStartRunnable)
                if (!holdStarted) {
                    // 快速點擊：送出單筆非連續手勢，避免兩段 continueStroke 被系統手勢排程丟棄
                    val x = lastX
                    val y = lastY
                    val p = Path().apply { moveTo(x, y); lineTo(x, y) }
                    val tapStroke = GestureDescription.StrokeDescription(p, 0L, TAP_DURATION_MS, false)
                    dispatchGesture(GestureDescription.Builder().addStroke(tapStroke).build(), null, null)
                    return
                }
                if (strokeInFlight) {
                    pendingRelease = true
                    return
                }
                finishActiveStrokeLocked()
            }
        }
    }

    private fun beginHoldStroke() {
        synchronized(stateLock) {
            if (!leftDown || holdStarted) return
            holdStarted = true
            val x = downX
            val y = downY
            val p = Path().apply { moveTo(x, y); lineTo(x + 0.5f, y + 0.5f) }
            val stroke = GestureDescription.StrokeDescription(p, 0L, STROKE_STEP_MS, true)
            activeStroke = stroke
            strokeInFlight = true
            dispatchStroke(stroke, x, y)
        }
    }

    private fun startContinuousDragLocked(fromX: Float, fromY: Float, toX: Float, toY: Float) {
        val p = Path().apply { moveTo(fromX, fromY); lineTo(toX, toY) }
        val stroke = GestureDescription.StrokeDescription(p, 0L, STROKE_STEP_MS, true)
        activeStroke = stroke
        strokeInFlight = true
        dispatchStroke(stroke, toX, toY)
    }

    private fun continueActiveStrokeLocked(fromX: Float, fromY: Float, toX: Float, toY: Float, willContinue: Boolean) {
        val current = activeStroke ?: return
        val p = Path().apply {
            moveTo(fromX, fromY)
            lineTo(toX, toY)
        }
        val next = current.continueStroke(p, 0L, STROKE_STEP_MS, willContinue)
        activeStroke = if (willContinue) next else null
        strokeInFlight = true
        dispatchStroke(next, toX, toY)
    }

    private fun finishActiveStrokeLocked() {
        val current = activeStroke ?: return
        val x = lastX
        val y = lastY
        val p = Path().apply { moveTo(x, y); lineTo(x, y) }
        val finalStroke = current.continueStroke(p, 0L, 20L, false)
        activeStroke = null
        strokeInFlight = true
        dispatchStroke(finalStroke, x, y)
    }

    private fun dispatchStroke(stroke: GestureDescription.StrokeDescription, endX: Float, endY: Float) {
        val gd = GestureDescription.Builder().addStroke(stroke).build()
        val ok = dispatchGesture(gd, object : GestureResultCallback() {
            override fun onCompleted(gestureDescription: GestureDescription?) {
                synchronized(stateLock) {
                    strokeInFlight = false
                    if (pendingRelease) {
                        pendingRelease = false
                        pendingMove = false
                        finishActiveStrokeLocked()
                    } else if (pendingMove && leftDown) {
                        pendingMove = false
                        continueActiveStrokeLocked(endX, endY, lastX, lastY, true)
                    } else if (!leftDown) {
                        activeStroke = null
                    }
                }
            }

            override fun onCancelled(gestureDescription: GestureDescription?) {
                synchronized(stateLock) {
                    strokeInFlight = false
                    pendingMove = false
                    pendingRelease = false
                    leftDown = false
                    activeStroke = null
                }
            }
        }, handler)
        if (!ok) {
            synchronized(stateLock) {
                strokeInFlight = false
                pendingMove = false
                pendingRelease = false
                leftDown = false
                activeStroke = null
            }
        }
    }

    private fun onWheel(dx: Int, dy: Int) {
        if (dy == 0 && dx == 0) return
        val (w, h) = screenBounds()
        val x: Float
        val y: Float
        synchronized(stateLock) {
            x = lastX.coerceIn(20f, w - 20f)
            y = lastY.coerceIn(20f, h - 20f)
        }
        val step = 280f
        val dyPx = if (dy > 0) -step else if (dy < 0) step else 0f
        val dxPx = if (dx > 0) -step else if (dx < 0) step else 0f
        val endX = (x + dxPx).coerceIn(10f, w - 10f)
        val endY = (y + dyPx).coerceIn(10f, h - 10f)
        val p = Path().apply {
            moveTo(x, y)
            lineTo(endX, endY)
        }
        val stroke = GestureDescription.StrokeDescription(p, 0L, 140L, false)
        dispatchGesture(GestureDescription.Builder().addStroke(stroke).build(), null, null)
    }

    private fun onKey(vk: Int, down: Boolean) {
        when (vk) {
            0x10, 0xA0, 0xA1 -> { shiftHeld = down; return }
            0x11, 0xA2, 0xA3 -> { ctrlHeld = down; return }
            0x12, 0xA4, 0xA5 -> { altHeld = down; return }
        }
        if (!down) return
        if (ctrlHeld) {
            when (vk) {
                0x56 -> { pasteIntoFocusedNode(); return } // Ctrl+V
                0x41 -> { selectAllOnFocusedNode(); return } // Ctrl+A
            }
            return
        }
        when (vk) {
            0xA6, 0x1B -> performGlobalAction(GLOBAL_ACTION_BACK) // BrowserBack / Escape
            0x5B, 0xAC -> performGlobalAction(GLOBAL_ACTION_HOME) // Win / BrowserHome
            0x09 -> if (altHeld) performGlobalAction(GLOBAL_ACTION_RECENTS) else onTypeText("\t")
            0x08, 0x2E -> deleteLastCharOnFocusedNode() // Backspace / Delete
            0x0D -> submitOrNewlineOnFocusedNode() // Enter
            0x20 -> onTypeText(" ")
            else -> {
                val ch = mapVkToChar(vk, shiftHeld)
                if (ch != null) onTypeText(ch)
            }
        }
    }

    private fun mapVkToChar(vk: Int, shift: Boolean): String? {
        if (vk in 0x41..0x5A) {
            val base = ('a'.code + (vk - 0x41)).toChar()
            return (if (shift) base.uppercaseChar() else base).toString()
        }
        if (vk in 0x30..0x39) {
            val shifted = ")!@#$%^&*("
            val idx = vk - 0x30
            return (if (shift) shifted[idx] else ('0'.code + idx).toChar()).toString()
        }
        if (vk in 0x60..0x69) {
            return ('0'.code + (vk - 0x60)).toChar().toString()
        }
        return when (vk) {
            0x6A -> "*"
            0x6B -> "+"
            0x6D -> "-"
            0x6E -> "."
            0x6F -> "/"
            0xBA -> if (shift) ":" else ";"
            0xBB -> if (shift) "+" else "="
            0xBC -> if (shift) "<" else ","
            0xBD -> if (shift) "_" else "-"
            0xBE -> if (shift) ">" else "."
            0xBF -> if (shift) "?" else "/"
            0xC0 -> if (shift) "~" else "`"
            0xDB -> if (shift) "{" else "["
            0xDC -> if (shift) "|" else "\\"
            0xDD -> if (shift) "}" else "]"
            0xDE -> if (shift) "\"" else "'"
            else -> null
        }
    }

    private fun findEditableFocus(): AccessibilityNodeInfo? {
        val direct = findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
        if (direct != null) {
            if (direct.isEditable) return direct
            direct.recycle()
        }
        rootInActiveWindow?.let { root ->
            findEditableRecursive(root)?.let { return it }
        }
        for (win in windows) {
            val wRoot = win.root ?: continue
            findEditableRecursive(wRoot)?.let { return it }
        }
        return null
    }

    private fun findEditableRecursive(node: AccessibilityNodeInfo): AccessibilityNodeInfo? {
        if (node.isFocused && node.isEditable) return node
        for (i in 0 until node.childCount) {
            val child = node.getChild(i) ?: continue
            val found = findEditableRecursive(child)
            if (found != null) {
                if (found !== child) child.recycle()
                node.recycle()
                return found
            }
            child.recycle()
        }
        return null
    }

    private fun nodeTextWithoutHint(node: AccessibilityNodeInfo): String {
        if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O && node.isShowingHintText) {
            return ""
        }
        return node.text?.toString() ?: ""
    }

    private fun pasteIntoFocusedNode() {
        val node = findEditableFocus()
        if (node == null) {
            NanoDeskInputMethodService.pasteFromClipboard()
            return
        }
        try {
            if (node.performAction(AccessibilityNodeInfo.ACTION_PASTE)) return
            if (NanoDeskInputMethodService.pasteFromClipboard()) return
            val cm = getSystemService(Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager
            val clipText = cm.primaryClip?.getItemAt(0)?.coerceToText(this)?.toString() ?: ""
            if (clipText.isNotEmpty()) {
                val existing = nodeTextWithoutHint(node)
                val args = Bundle().apply {
                    putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, existing + clipText)
                }
                node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
            }
        } finally {
            node.recycle()
        }
    }

    private fun selectAllOnFocusedNode() {
        val node = findEditableFocus() ?: return
        try {
            val len = nodeTextWithoutHint(node).length
            if (len > 0) {
                val args = Bundle().apply {
                    putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, 0)
                    putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, len)
                }
                node.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION, args)
            }
        } finally {
            node.recycle()
        }
    }

    private fun onAppCommand(command: Int) {
        when (command) {
            1 -> performGlobalAction(GLOBAL_ACTION_BACK) // APPCOMMAND_BROWSER_BACKWARD
            2 -> performGlobalAction(GLOBAL_ACTION_HOME)
        }
    }

    private fun onTypeText(text: String) {
        if (text.isEmpty()) return
        if (NanoDeskInputMethodService.commitText(text)) return
        val node = findEditableFocus() ?: return
        try {
            val existing = nodeTextWithoutHint(node)
            val args = Bundle().apply {
                putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, existing + text)
            }
            if (!node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)) {
                val cm = getSystemService(Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager
                cm.setPrimaryClip(android.content.ClipData.newPlainText("NanoDesk", text))
                node.performAction(AccessibilityNodeInfo.ACTION_PASTE)
            }
        } finally {
            node.recycle()
        }
    }

    private fun deleteLastCharOnFocusedNode() {
        if (NanoDeskInputMethodService.deleteBackspace()) return
        val node = findEditableFocus() ?: return
        try {
            val existing = nodeTextWithoutHint(node)
            if (existing.isEmpty()) return
            val args = Bundle().apply {
                putCharSequence(
                    AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE,
                    existing.substring(0, existing.length - 1)
                )
            }
            node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
        } finally {
            node.recycle()
        }
    }

    private fun submitOrNewlineOnFocusedNode() {
        if (NanoDeskInputMethodService.sendEnter()) return
        val node = findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: return
        try {
            if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.R) {
                if (node.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER.id)) {
                    return
                }
            }
            if (node.isEditable) {
                val existing = nodeTextWithoutHint(node)
                val args = Bundle().apply {
                    putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, existing + "\n")
                }
                node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
            }
        } finally {
            node.recycle()
        }
    }

    private fun cleanupActiveInput(reason: String) {
        handler.removeCallbacks(holdStartRunnable)
        synchronized(stateLock) {
            altHeld = false
            ctrlHeld = false
            shiftHeld = false
            pendingMove = false
            holdStarted = false
            if (leftDown) {
                leftDown = false
                if (strokeInFlight) {
                    pendingRelease = true
                } else {
                    finishActiveStrokeLocked()
                }
            } else {
                activeStroke = null
            }
        }
        Log.d(TAG, "Cleaned up active input ($reason)")
    }
}
