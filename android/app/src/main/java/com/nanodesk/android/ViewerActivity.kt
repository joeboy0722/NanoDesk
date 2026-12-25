package com.nanodesk.android

import android.app.Activity
import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.SurfaceTexture
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.OpenableColumns
import android.text.Editable
import android.text.TextWatcher
import android.util.Log
import android.view.Gravity
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.Surface
import android.view.TextureView
import android.view.View
import android.view.WindowInsets
import android.view.inputmethod.InputMethodManager
import android.widget.Button
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import org.json.JSONArray
import org.json.JSONObject

/**
 * Android 主控端遠端觀看與操作畫面（TextureView + 授權登入面板 + 統一工具列）。
 * 支援加密通道建立後再授權登入、主控權接管/釋放、文字對話、成員與連線資訊、協同指示筆、
 * 直接觸控／觸控板、雙指縮放平移、全螢幕、虛擬鍵盤、音訊、剪貼簿與檔案傳輸。
 */
class ViewerActivity : Activity(), NanoDeskCore.Listener, TextureView.SurfaceTextureListener {

    companion object {
        const val EXTRA_TARGET_ID = "target_id"
        const val EXTRA_PASSWORD = "password"
        private const val REQ_PICK_FILE = 3001
        private const val TAG = "NanoDeskViewer"
    }

    private enum class InputMode { DIRECT_TOUCH, TRACKPAD }

    private lateinit var viewerRoot: FrameLayout
    private lateinit var textureView: TextureView
    private lateinit var laserOverlayContainer: FrameLayout
    private lateinit var laserView: LaserOverlayView
    private var decoderSurface: Surface? = null

    private lateinit var authPanel: LinearLayout
    private lateinit var tvAuthHint: TextView
    private lateinit var btnRequestAuth: Button
    private lateinit var etViewerPwd: EditText
    private lateinit var btnPwdLogin: Button

    private lateinit var topToolbarContainer: LinearLayout
    private lateinit var collapsedPill: LinearLayout
    private lateinit var tvCollapsedStatus: TextView
    private lateinit var expandedToolbar: LinearLayout
    private lateinit var tvViewerStatus: TextView
    private lateinit var btnCollapseBar: Button
    private lateinit var btnViewerDisconnect: Button
    private lateinit var toolButtonRow: LinearLayout

    private lateinit var btnKeyboard: Button
    private lateinit var btnInputMode: Button
    private lateinit var btnControlToggle: Button
    private lateinit var btnLaser: Button
    private lateinit var btnChat: Button
    private lateinit var btnAudio: Button
    private lateinit var btnClipboard: Button
    private lateinit var btnFile: Button
    private lateinit var btnMonitor: Button
    private lateinit var btnMembersInfo: Button
    private lateinit var btnResetZoom: Button
    private lateinit var btnFullscreen: Button

    private lateinit var chatPanel: LinearLayout
    private lateinit var chatScroll: ScrollView
    private lateinit var tvChatHistory: TextView
    private lateinit var etChatInput: EditText
    private lateinit var btnSendChat: Button

    private lateinit var keyboardBar: LinearLayout
    private lateinit var shortcutRow: LinearLayout
    private lateinit var etTextInput: EditText
    private lateinit var btnSendText: Button
    private lateinit var cursorView: CursorOverlayView

    private lateinit var decoder: H264SurfaceDecoder
    private lateinit var scaleDetector: ScaleGestureDetector
    private val audioController = AudioController()
    private var audioEnabled = false
    private val mainHandler = Handler(Looper.getMainLooper())

    private var targetId = ""
    private var pendingPassword = ""
    private var usedPassword = ""
    private var activeSid = ""
    private var videoSessionGen = 0L
    private var videoEpoch = 0L
    @Volatile private var lastVideoDecodedAtMs = 0L
    private var remoteRole = 0
    private var clipAttached = false
    private val videoWatchdog = object : Runnable {
        override fun run() {
            val sid = activeSid
            if (sid.isNotEmpty() && videoSessionGen > 0L && lastVideoDecodedAtMs > 0L) {
                val stalledMs = System.currentTimeMillis() - lastVideoDecodedAtMs
                if (stalledMs > 2800L) {
                    Log.w(TAG, "Video stall detected (${stalledMs}ms), requesting recovery epoch=$videoEpoch")
                    NanoDeskCore.videoFeedback(sid, videoSessionGen, videoEpoch, false)
                    decoder.reset(requestKey = true)
                    lastVideoDecodedAtMs = System.currentTimeMillis()
                }
            }
            mainHandler.postDelayed(this, 1500L)
        }
    }
    private var myControlId = ""
    private var hasControl = false
    private var localHostActive = false
    private var laserMode = false
    private var monitorCount = 1
    private var currentMonitor = 0
    private var membersSummary = ""

    private var videoW = 1280
    private var videoH = 720
    private var zoomScale = 1.0f
    private var panX = 0f
    private var panY = 0f
    private var fullscreen = false
    private var inputMode = InputMode.DIRECT_TOUCH
    private var loggedFirstFrame = false

    // 觸控與觸控板狀態
    private var cursorX = 0.5
    private var cursorY = 0.5
    private var lastTouchX = 0f
    private var lastTouchY = 0f
    private var downTimeMs = 0L
    private var downRawX = 0f
    private var downRawY = 0f
    private var isDragging = false
    private var isPanning = false

    // 修飾鍵狀態
    private var modCtrl = false
    private var modAlt = false
    private var modShift = false
    private var modWin = false
    private var suppressTextWatch = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        targetId = intent.getStringExtra(EXTRA_TARGET_ID)?.trim() ?: ""
        pendingPassword = intent.getStringExtra(EXTRA_PASSWORD) ?: ""
        if (targetId.isEmpty()) {
            finish()
            return
        }

        val settings = SecureStore.loadSettings(this)
        inputMode = if (settings.defaultTrackpad) InputMode.TRACKPAD else InputMode.DIRECT_TOUCH

        setContentView(R.layout.activity_viewer)
        bindViews()
        setupEdgeToEdgeInsets()
        buildToolButtons()
        setupToolbarAndPanels()

        decoder = H264SurfaceDecoder(object : H264SurfaceDecoder.Callbacks {
            override fun onVideoSizeChanged(width: Int, height: Int) {
                mainHandler.post {
                    videoW = width.coerceAtLeast(1)
                    videoH = height.coerceAtLeast(1)
                    updateSurfaceLayout()
                }
            }

            override fun onIdrDecoded() {
                lastVideoDecodedAtMs = System.currentTimeMillis()
                val sid = activeSid
                if (sid.isNotEmpty()) {
                    NanoDeskCore.videoFeedback(sid, videoSessionGen, videoEpoch, true)
                }
            }

            override fun onRequestKeyframe() {
                val sid = activeSid
                if (sid.isNotEmpty()) {
                    NanoDeskCore.sendControl(sid, """{"type":"request_keyframe"}""")
                }
            }

            override fun onDecoderError(message: String) {
                val sid = activeSid
                if (sid.isNotEmpty() && videoSessionGen > 0L) {
                    NanoDeskCore.videoFeedback(sid, videoSessionGen, videoEpoch, false)
                }
                mainHandler.post { setStatusText("解碼重建中：$message") }
            }
        })
        decoder.start()

        setupTouchAndScale()
        NanoDeskCore.addListener(this)

        val rc = NanoDeskCore.connect(targetId)
        if (rc != 0) {
            setStatusText("連線失敗：${NanoDeskCore.lastError()}")
        } else {
            setStatusText(getString(R.string.viewer_connecting, targetId))
        }
    }

    override fun onResume() {
        super.onResume()
        val sid = activeSid
        if (sid.isNotEmpty() && clipAttached && remoteRole >= 2 && !localHostActive) {
            NanoDeskCore.notifyClipboardChanged()
        }
    }

    override fun onDestroy() {
        mainHandler.removeCallbacks(videoWatchdog)
        NanoDeskCore.removeListener(this)
        if (audioEnabled && activeSid.isNotEmpty()) {
            NanoDeskCore.setAudioEnabled(activeSid, false)
        }
        audioController.stopPlayback()
        if (activeSid.isNotEmpty()) {
            NanoDeskCore.clipDetach(activeSid)
            NanoDeskCore.cancelFiles(activeSid)
            if (remoteRole >= 2) {
                NanoDeskCore.sendControl(activeSid, """{"type":"release_all_keys"}""")
            }
            NanoDeskCore.disconnect(activeSid)
            activeSid = ""
        }
        decoder.setSurface(null)
        decoderSurface?.release()
        decoderSurface = null
        decoder.release()
        super.onDestroy()
    }

    private fun bindViews() {
        viewerRoot = findViewById(R.id.viewerRoot)
        textureView = findViewById(R.id.textureView)
        textureView.surfaceTextureListener = this
        laserOverlayContainer = findViewById(R.id.laserOverlayContainer)
        laserView = LaserOverlayView(this)
        laserOverlayContainer.addView(
            laserView,
            FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT)
        )
        cursorView = CursorOverlayView(this)
        laserOverlayContainer.addView(
            cursorView,
            FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT)
        )

        authPanel = findViewById(R.id.authPanel)
        tvAuthHint = findViewById(R.id.tvAuthHint)
        btnRequestAuth = findViewById(R.id.btnRequestAuth)
        etViewerPwd = findViewById(R.id.etViewerPwd)
        btnPwdLogin = findViewById(R.id.btnPwdLogin)

        topToolbarContainer = findViewById(R.id.topToolbarContainer)
        collapsedPill = findViewById(R.id.collapsedPill)
        tvCollapsedStatus = findViewById(R.id.tvCollapsedStatus)
        expandedToolbar = findViewById(R.id.expandedToolbar)
        tvViewerStatus = findViewById(R.id.tvViewerStatus)
        btnCollapseBar = findViewById(R.id.btnCollapseBar)
        btnViewerDisconnect = findViewById(R.id.btnViewerDisconnect)
        toolButtonRow = findViewById(R.id.toolButtonRow)

        chatPanel = findViewById(R.id.chatPanel)
        chatScroll = findViewById(R.id.chatScroll)
        tvChatHistory = findViewById(R.id.tvChatHistory)
        etChatInput = findViewById(R.id.etChatInput)
        btnSendChat = findViewById(R.id.btnSendChat)

        keyboardBar = findViewById(R.id.keyboardBar)
        shortcutRow = findViewById(R.id.shortcutRow)
        etTextInput = findViewById(R.id.etTextInput)
        btnSendText = findViewById(R.id.btnSendText)
    }

    private fun buildToolButtons() {
        val d = resources.displayMetrics.density
        val hPx = (34 * d).toInt()
        val padH = (10 * d).toInt()
        val mEnd = (6 * d).toInt()

        fun makeToolBtn(labelRes: Int, iconRes: Int): Button = Button(this).apply {
            setText(labelRes)
            textSize = 12f
            isAllCaps = false
            setTextColor(Color.WHITE)
            setBackgroundColor(0x26FFFFFF)
            minWidth = 0
            minimumWidth = 0
            setPadding(padH, 0, padH, 0)
            compoundDrawablePadding = (5 * d).toInt()
            val dr = getDrawable(iconRes)?.mutate()
            dr?.setBounds(0, 0, (16 * d).toInt(), (16 * d).toInt())
            dr?.setTint(Color.WHITE)
            setCompoundDrawables(dr, null, null, null)
            layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, hPx).apply {
                marginEnd = mEnd
            }
        }

        btnKeyboard = makeToolBtn(R.string.btn_keyboard, R.drawable.ic_keyboard)
        btnInputMode = makeToolBtn(
            if (inputMode == InputMode.DIRECT_TOUCH) R.string.mode_direct else R.string.mode_trackpad,
            R.drawable.ic_touch
        )
        btnControlToggle = makeToolBtn(R.string.btn_control_take, R.drawable.ic_touch)
        btnLaser = makeToolBtn(R.string.btn_laser, R.drawable.ic_touch)
        btnChat = makeToolBtn(R.string.btn_chat, R.drawable.ic_clipboard)
        btnAudio = makeToolBtn(R.string.btn_audio_off, R.drawable.ic_audio)
        btnClipboard = makeToolBtn(R.string.btn_clipboard, R.drawable.ic_clipboard)
        btnFile = makeToolBtn(R.string.btn_file, R.drawable.ic_folder)
        btnMonitor = makeToolBtn(R.string.btn_monitor, R.drawable.ic_monitor).apply {
            visibility = View.GONE
        }
        btnMembersInfo = makeToolBtn(R.string.btn_members, R.drawable.ic_monitor)
        btnResetZoom = makeToolBtn(R.string.btn_reset_zoom, R.drawable.ic_fullscreen)
        btnFullscreen = makeToolBtn(R.string.btn_fullscreen, R.drawable.ic_fullscreen)

        listOf(
            btnKeyboard, btnInputMode, btnControlToggle, btnLaser, btnChat,
            btnAudio, btnClipboard, btnFile, btnMonitor, btnMembersInfo, btnResetZoom, btnFullscreen
        ).forEach { toolButtonRow.addView(it) }
    }

    private fun setupEdgeToEdgeInsets() {
        val dp8 = (8 * resources.displayMetrics.density).toInt()
        viewerRoot.setOnApplyWindowInsetsListener { _, insets ->
            val top: Int
            val bottom: Int
            val left: Int
            val right: Int
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                val sys = insets.getInsets(WindowInsets.Type.systemBars())
                top = sys.top; bottom = sys.bottom; left = sys.left; right = sys.right
            } else {
                @Suppress("DEPRECATION")
                top = insets.systemWindowInsetTop
                @Suppress("DEPRECATION")
                bottom = insets.systemWindowInsetBottom
                @Suppress("DEPRECATION")
                left = insets.systemWindowInsetLeft
                @Suppress("DEPRECATION")
                right = insets.systemWindowInsetRight
            }
            topToolbarContainer.setPadding(dp8 + left, dp8 + top, dp8 + right, dp8)
            for (panel in listOf(keyboardBar, chatPanel)) {
                val lp = panel.layoutParams as FrameLayout.LayoutParams
                lp.setMargins(dp8 + left, dp8, dp8 + right, dp8 + bottom)
                panel.layoutParams = lp
            }
            insets
        }
    }

    private fun setupToolbarAndPanels() {
        btnCollapseBar.setOnClickListener { setToolbarCollapsed(true) }
        collapsedPill.setOnClickListener { setToolbarCollapsed(false) }
        btnViewerDisconnect.setOnClickListener { finish() }

        btnRequestAuth.setOnClickListener {
            sendJson("""{"type":"auth_request"}""")
            tvAuthHint.text = "已送出授權請求，等待對方確認…"
        }
        btnPwdLogin.setOnClickListener {
            val pwd = etViewerPwd.text.toString()
            if (pwd.isNotEmpty()) {
                submitPasswordLogin(pwd)
            }
        }

        btnInputMode.setOnClickListener {
            inputMode = if (inputMode == InputMode.DIRECT_TOUCH) InputMode.TRACKPAD else InputMode.DIRECT_TOUCH
            btnInputMode.setText(
                if (inputMode == InputMode.DIRECT_TOUCH) R.string.mode_direct else R.string.mode_trackpad
            )
            cursorView.updateCursor(cursorX.toFloat(), cursorY.toFloat(), inputMode == InputMode.TRACKPAD && remoteRole >= 2)
        }
        btnControlToggle.setOnClickListener {
            if (remoteRole < 2) return@setOnClickListener
            if (hasControl) {
                sendJson("""{"type":"release_control"}""")
            } else {
                sendJson("""{"type":"take_control"}""")
            }
        }
        btnLaser.setOnClickListener {
            laserMode = !laserMode
            btnLaser.setBackgroundColor(if (laserMode) getColor(R.color.nd_blue) else 0x26FFFFFF)
        }
        btnChat.setOnClickListener {
            keyboardBar.visibility = View.GONE
            chatPanel.visibility = if (chatPanel.visibility == View.VISIBLE) View.GONE else View.VISIBLE
        }
        btnSendChat.setOnClickListener {
            val msg = etChatInput.text.toString().trim()
            if (msg.isNotEmpty() && activeSid.isNotEmpty()) {
                val rc = NanoDeskCore.sendChat(activeSid, msg)
                if (rc == 0) {
                    appendChatLine("我：$msg")
                    etChatInput.text.clear()
                } else {
                    setStatusText("對話失敗：${NanoDeskCore.lastError()}")
                }
            }
        }

        btnKeyboard.setOnClickListener {
            chatPanel.visibility = View.GONE
            toggleKeyboard()
        }
        btnAudio.setOnClickListener { toggleAudio() }
        btnClipboard.setOnClickListener { showClipboardMenu() }
        btnFile.setOnClickListener { showFileMenu() }
        btnMonitor.setOnClickListener { switchNextMonitor() }
        btnMembersInfo.setOnClickListener { showMembersAndDiagnosticsDialog() }
        btnResetZoom.setOnClickListener { resetTransform() }
        btnFullscreen.setOnClickListener { toggleFullscreen() }

        buildShortcutButtons()

        etTextInput.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {
                if (suppressTextWatch || s == null || remoteRole < 2) return
                val added = s.subSequence(start, start + count).toString()
                if (added.isNotEmpty()) sendTypeText(added)
            }
            override fun afterTextChanged(s: Editable?) {
                if (suppressTextWatch || s == null || s.isEmpty()) return
                suppressTextWatch = true
                s.clear()
                suppressTextWatch = false
            }
        })
        etTextInput.setOnKeyListener { _, keyCode, event ->
            if (remoteRole >= 2 && event.action == KeyEvent.ACTION_DOWN) {
                when (keyCode) {
                    KeyEvent.KEYCODE_DEL -> { sendKey("Backspace", true); sendKey("Backspace", false); return@setOnKeyListener true }
                    KeyEvent.KEYCODE_ENTER -> { sendKey("Enter", true); sendKey("Enter", false); return@setOnKeyListener true }
                }
            }
            false
        }
        btnSendText.setOnClickListener {
            val txt = etTextInput.text.toString()
            if (txt.isNotEmpty() && remoteRole >= 2) {
                sendTypeText(txt)
                suppressTextWatch = true
                etTextInput.text.clear()
                suppressTextWatch = false
            }
        }
    }

    private fun submitPasswordLogin(pwd: String) {
        usedPassword = pwd
        val payload = JSONObject().apply {
            put("type", "auth_login")
            put("password", pwd)
        }
        sendJson(payload.toString())
        tvAuthHint.text = "正在驗證密碼…"
    }

    private fun buildShortcutButtons() {
        val d = resources.displayMetrics.density
        val padH = (10 * d).toInt()
        val heightPx = (32 * d).toInt()
        val marginEnd = (6 * d).toInt()

        fun makeBtn(label: String): Button = Button(this).apply {
            text = label
            textSize = 11f
            isAllCaps = false
            setTextColor(Color.WHITE)
            setBackgroundColor(0x26FFFFFF)
            minWidth = 0
            minimumWidth = 0
            setPadding(padH, 0, padH, 0)
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                heightPx
            ).apply { this.marginEnd = marginEnd }
        }

        fun addMod(label: String, getter: () -> Boolean, setter: (Boolean) -> Unit, code: String) {
            val btn = makeBtn(label)
            btn.setOnClickListener {
                val next = !getter()
                setter(next)
                btn.setBackgroundColor(if (next) getColor(R.color.nd_blue) else 0x26FFFFFF)
                sendKey(code, next)
            }
            shortcutRow.addView(btn)
        }

        fun addTap(label: String, code: String) {
            val btn = makeBtn(label)
            btn.setOnClickListener {
                sendKey(code, true)
                sendKey(code, false)
            }
            shortcutRow.addView(btn)
        }

        addMod("Ctrl", { modCtrl }, { modCtrl = it }, "ControlLeft")
        addMod("Alt", { modAlt }, { modAlt = it }, "AltLeft")
        addMod("Shift", { modShift }, { modShift = it }, "ShiftLeft")
        addMod("Win", { modWin }, { modWin = it }, "MetaLeft")
        addTap("Esc", "Escape")
        addTap("Tab", "Tab")
        addTap("BS", "Backspace")
        addTap("Ent", "Enter")
        shortcutRow.addView(makeBtn("Win+D").apply {
            setOnClickListener { sendJson("""{"type":"special_key","key":"win_d"}""") }
        })
        shortcutRow.addView(makeBtn("Alt+Tab").apply {
            setOnClickListener { sendJson("""{"type":"special_key","key":"alt_tab"}""") }
        })
    }

    private fun setToolbarCollapsed(collapsed: Boolean) {
        expandedToolbar.visibility = if (collapsed) View.GONE else View.VISIBLE
        collapsedPill.visibility = if (collapsed) View.VISIBLE else View.GONE
    }

    private fun setStatusText(text: String) {
        tvViewerStatus.text = text
        tvCollapsedStatus.text = text
    }

    private fun appendChatLine(line: String) {
        val cur = tvChatHistory.text.toString()
        tvChatHistory.text = if (cur.isEmpty()) line else "$cur\n$line"
        chatScroll.post { chatScroll.fullScroll(View.FOCUS_DOWN) }
    }

    private fun showMembersAndDiagnosticsDialog() {
        val diagJson = if (activeSid.isNotEmpty()) NanoDeskCore.getVideoDiagnosticsJson(activeSid) else "{}"
        val diagObj = runCatching { JSONObject(diagJson) }.getOrNull() ?: JSONObject()
        val msg = buildString {
            append("遠端 ID：").append(targetId).append("\n")
            if (membersSummary.isNotEmpty()) {
                append("\n連線成員：\n").append(membersSummary).append("\n")
            }
            append("\n連線與影像資訊：\n")
            append("視訊尺寸：").append(videoW).append("x").append(videoH).append("\n")
            if (diagObj.length() > 0) {
                append("Diagnostics：").append(diagObj.toString(2))
            }
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.btn_members)
            .setMessage(msg)
            .setPositiveButton(R.string.btn_cancel, null)
            .show()
    }

    private fun toggleAudio() {
        val sid = activeSid
        if (sid.isEmpty()) return
        val next = !audioEnabled
        if (next) audioController.startPlayback() else audioController.stopPlayback()
        val rc = NanoDeskCore.setAudioEnabled(sid, next)
        if (rc == 0) {
            audioEnabled = next
            btnAudio.setText(if (next) R.string.btn_audio_on else R.string.btn_audio_off)
        } else {
            audioController.stopPlayback()
            setStatusText("音訊切換失敗：${NanoDeskCore.lastError()}")
        }
    }

    private fun showClipboardMenu() {
        if (remoteRole < 2) {
            setStatusText(getString(R.string.role_view))
            return
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.btn_clipboard)
            .setMessage("受 Android 10+ 隱私限制，僅於前景主動操作時讀寫本機剪貼簿。")
            .setPositiveButton("送出本機剪貼簿") { _, _ ->
                val sid = activeSid
                if (sid.isEmpty()) return@setPositiveButton
                if (!hasControl && !localHostActive) sendJson("""{"type":"take_control"}""")
                val rc = NanoDeskCore.clipManualPush(sid, false)
                if (rc == 0) {
                    setStatusText("已送出本機剪貼簿")
                    android.widget.Toast.makeText(this, "已送出本機剪貼簿", android.widget.Toast.LENGTH_SHORT).show()
                } else {
                    val err = NanoDeskCore.lastError()
                    setStatusText(err.ifEmpty { "送出剪貼簿失敗" })
                    android.widget.Toast.makeText(this, err.ifEmpty { "送出剪貼簿失敗" }, android.widget.Toast.LENGTH_SHORT).show()
                }
            }
            .setNeutralButton("取得遠端剪貼簿") { _, _ ->
                val sid = activeSid
                if (sid.isEmpty()) return@setNeutralButton
                if (!hasControl && !localHostActive) sendJson("""{"type":"take_control"}""")
                NanoDeskCore.clipPull(sid)
            }
            .setNegativeButton(R.string.btn_cancel, null)
            .show()
    }

    private fun showFileMenu() {
        if (remoteRole < 2) {
            setStatusText(getString(R.string.role_view))
            return
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.btn_file)
            .setPositiveButton("選擇檔案傳送 (SAF)") { _, _ ->
                val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                    addCategory(Intent.CATEGORY_OPENABLE)
                    type = "*/*"
                }
                @Suppress("DEPRECATION")
                startActivityForResult(intent, REQ_PICK_FILE)
            }
            .setNeutralButton("取消進行中傳輸") { _, _ ->
                if (activeSid.isNotEmpty()) NanoDeskCore.cancelFiles(activeSid)
            }
            .setNegativeButton(R.string.btn_cancel, null)
            .show()
    }

    @Deprecated("使用原生 Activity.onActivityResult 避免額外 AndroidX 相依性")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == REQ_PICK_FILE && resultCode == RESULT_OK) {
            data?.data?.let { stageAndSendFile(it) }
        }
    }

    private fun stageAndSendFile(uri: Uri) {
        val sid = activeSid
        if (sid.isEmpty()) return
        Thread {
            runCatching {
                var name = "upload.bin"
                contentResolver.query(uri, null, null, null, null)?.use { c ->
                    val idx = c.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    if (idx >= 0 && c.moveToFirst()) name = c.getString(idx) ?: name
                }
                val safeName = name.replace(Regex("[\\\\/:*?\"<>|]"), "_").trim('.').ifEmpty { "upload.bin" }
                val outDir = java.io.File(filesDir, "outbound").apply { mkdirs() }
                val staged = java.io.File(outDir, safeName)
                contentResolver.openInputStream(uri)?.use { input ->
                    staged.outputStream().use { output -> input.copyTo(output) }
                } ?: error("無法讀取選取檔案")
                val rc = NanoDeskCore.sendFile(sid, staged.absolutePath)
                mainHandler.post {
                    setStatusText(if (rc == 0) "傳檔開始：$safeName" else "傳檔失敗：${NanoDeskCore.lastError()}")
                }
            }.onFailure { err ->
                mainHandler.post { setStatusText("讀取檔案失敗：${err.message}") }
            }
        }.start()
    }

    override fun onAudioPCM(pcm: ShortArray) {
        if (audioEnabled) audioController.writePlaybackPCM(pcm)
    }

    private fun toggleKeyboard() {
        val show = keyboardBar.visibility != View.VISIBLE
        keyboardBar.visibility = if (show) View.VISIBLE else View.GONE
        val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        if (show) {
            etTextInput.requestFocus()
            imm.showSoftInput(etTextInput, InputMethodManager.SHOW_IMPLICIT)
        } else {
            imm.hideSoftInputFromWindow(etTextInput.windowToken, 0)
        }
    }

    private fun toggleFullscreen() {
        fullscreen = !fullscreen
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = if (fullscreen) {
            (View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                or View.SYSTEM_UI_FLAG_FULLSCREEN
                or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION)
        } else {
            View.SYSTEM_UI_FLAG_VISIBLE
        }
    }

    private fun switchNextMonitor() {
        if (monitorCount <= 1 || remoteRole < 2) return
        val next = (currentMonitor + 1) % monitorCount
        sendJson("""{"type":"switch_monitor","index":$next}""")
    }

    private fun resetTransform() {
        zoomScale = 1.0f; panX = 0f; panY = 0f
        applyTransform()
    }

    private fun applyTransform() {
        for (v in listOf(textureView, laserOverlayContainer)) {
            v.scaleX = zoomScale
            v.scaleY = zoomScale
            v.translationX = panX
            v.translationY = panY
        }
    }

    private fun updateSurfaceLayout() {
        val cw = viewerRoot.width
        val ch = viewerRoot.height
        if (cw <= 0 || ch <= 0 || videoW <= 0 || videoH <= 0) return
        val scale = minOf(cw.toFloat() / videoW, ch.toFloat() / videoH)
        val w = (videoW * scale).toInt().coerceAtLeast(1)
        val h = (videoH * scale).toInt().coerceAtLeast(1)
        val lp = FrameLayout.LayoutParams(w, h, Gravity.CENTER)
        textureView.layoutParams = lp
        laserOverlayContainer.layoutParams = FrameLayout.LayoutParams(w, h, Gravity.CENTER)
    }

    private fun setupTouchAndScale() {
        scaleDetector = ScaleGestureDetector(this, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
            override fun onScale(detector: ScaleGestureDetector): Boolean {
                zoomScale = (zoomScale * detector.scaleFactor).coerceIn(1.0f, 4.0f)
                applyTransform()
                return true
            }
        })

        viewerRoot.setOnTouchListener { _, ev ->
            scaleDetector.onTouchEvent(ev)
            if (ev.pointerCount >= 2) {
                handleTwoFingerGesture(ev)
                return@setOnTouchListener true
            }
            if (laserMode) {
                val (fx, fy) = mapToNormalized(ev.x, ev.y)
                if (ev.actionMasked == MotionEvent.ACTION_DOWN || ev.actionMasked == MotionEvent.ACTION_MOVE) {
                    sendJson("""{"type":"laser_move","x":$fx,"y":$fy}""")
                }
                return@setOnTouchListener true
            }
            if (remoteRole < 2) return@setOnTouchListener true
            if (inputMode == InputMode.DIRECT_TOUCH) handleDirectTouch(ev) else handleTrackpadTouch(ev)
            true
        }
    }

    private fun handleTwoFingerGesture(ev: MotionEvent) {
        when (ev.actionMasked) {
            MotionEvent.ACTION_POINTER_DOWN -> {
                if (isDragging) { sendMouseButton(0, false); isDragging = false }
                isPanning = true
                lastTouchX = (ev.getX(0) + ev.getX(1)) / 2f
                lastTouchY = (ev.getY(0) + ev.getY(1)) / 2f
            }
            MotionEvent.ACTION_MOVE -> if (isPanning && ev.pointerCount >= 2) {
                val cx = (ev.getX(0) + ev.getX(1)) / 2f
                val cy = (ev.getY(0) + ev.getY(1)) / 2f
                val dx = cx - lastTouchX
                val dy = cy - lastTouchY
                if (inputMode == InputMode.TRACKPAD && zoomScale <= 1.05f) {
                    if (kotlin.math.abs(dy) > 12f) sendMouseWheel(0, if (dy < 0) 120 else -120)
                } else {
                    panX += dx; panY += dy; applyTransform()
                }
                lastTouchX = cx; lastTouchY = cy
            }
            MotionEvent.ACTION_POINTER_UP, MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> isPanning = false
        }
    }

    private fun mapToNormalized(viewX: Float, viewY: Float): Pair<Double, Double> {
        val sw = textureView.width.toFloat().coerceAtLeast(1f)
        val sh = textureView.height.toFloat().coerceAtLeast(1f)
        val localX = (viewX - textureView.left - textureView.translationX - sw / 2f) / zoomScale + sw / 2f
        val localY = (viewY - textureView.top - textureView.translationY - sh / 2f) / zoomScale + sh / 2f
        return (localX / sw).toDouble().coerceIn(0.0, 1.0) to (localY / sh).toDouble().coerceIn(0.0, 1.0)
    }

    private fun handleDirectTouch(ev: MotionEvent) {
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downTimeMs = ev.eventTime; downRawX = ev.x; downRawY = ev.y; isDragging = false
                val (fx, fy) = mapToNormalized(ev.x, ev.y)
                cursorX = fx; cursorY = fy; sendMouseMove(fx, fy)
            }
            MotionEvent.ACTION_MOVE -> {
                val (fx, fy) = mapToNormalized(ev.x, ev.y)
                if (!isDragging && kotlin.math.hypot((ev.x - downRawX).toDouble(), (ev.y - downRawY).toDouble()) > 12.0) {
                    isDragging = true; sendMouseButton(0, true)
                }
                cursorX = fx; cursorY = fy; sendMouseMove(fx, fy)
            }
            MotionEvent.ACTION_UP -> {
                val (fx, fy) = mapToNormalized(ev.x, ev.y)
                sendMouseMove(fx, fy)
                if (isDragging) {
                    sendMouseButton(0, false); isDragging = false
                } else if (ev.eventTime - downTimeMs >= 500L) {
                    sendMouseButton(2, true); sendMouseButton(2, false)
                } else {
                    sendMouseButton(0, true); sendMouseButton(0, false)
                }
            }
            MotionEvent.ACTION_CANCEL -> if (isDragging) { sendMouseButton(0, false); isDragging = false }
        }
    }

    private fun handleTrackpadTouch(ev: MotionEvent) {
        val sw = viewerRoot.width.toDouble().coerceAtLeast(1.0)
        val sh = viewerRoot.height.toDouble().coerceAtLeast(1.0)
        when (ev.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downTimeMs = ev.eventTime; downRawX = ev.x; downRawY = ev.y
                lastTouchX = ev.x; lastTouchY = ev.y
            }
            MotionEvent.ACTION_MOVE -> {
                val dx = (ev.x - lastTouchX) / sw
                val dy = (ev.y - lastTouchY) / sh
                lastTouchX = ev.x; lastTouchY = ev.y
                cursorX = (cursorX + dx * 1.4).coerceIn(0.0, 1.0)
                cursorY = (cursorY + dy * 1.4).coerceIn(0.0, 1.0)
                cursorView.updateCursor(cursorX.toFloat(), cursorY.toFloat(), true)
                sendMouseMove(cursorX, cursorY)
            }
            MotionEvent.ACTION_UP -> {
                val dist = kotlin.math.hypot((ev.x - downRawX).toDouble(), (ev.y - downRawY).toDouble())
                if (dist < 14.0) {
                    if (ev.eventTime - downTimeMs >= 500L) {
                        sendMouseButton(2, true); sendMouseButton(2, false)
                    } else {
                        sendMouseButton(0, true); sendMouseButton(0, false)
                    }
                }
            }
        }
    }

    private fun sendJson(json: String) {
        val sid = activeSid
        if (sid.isNotEmpty()) NanoDeskCore.sendControl(sid, json)
    }
    private fun sendMouseMove(fx: Double, fy: Double) = sendJson("""{"type":"mouse_move","x":$fx,"y":$fy}""")
    private fun sendMouseButton(button: Int, down: Boolean) = sendJson("""{"type":"mouse_button","button":$button,"isDown":$down}""")
    private fun sendMouseWheel(dx: Int, dy: Int) = sendJson("""{"type":"mouse_wheel","deltaX":$dx,"deltaY":$dy}""")
    private fun sendKey(code: String, down: Boolean) = sendJson("""{"type":"key","code":"$code","isDown":$down}""")
    private fun sendTypeText(text: String) = sendJson(JSONObject().apply {
        put("type", "type_text"); put("text", text)
    }.toString())

    override fun onSurfaceTextureAvailable(st: SurfaceTexture, width: Int, height: Int) {
        decoderSurface?.release()
        val s = Surface(st)
        decoderSurface = s
        decoder.setSurface(s)
        updateSurfaceLayout()
    }

    override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, width: Int, height: Int) {
        updateSurfaceLayout()
    }

    override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
        decoder.setSurface(null)
        decoderSurface?.release()
        decoderSurface = null
        return true
    }

    override fun onSurfaceTextureUpdated(st: SurfaceTexture) {}

    override fun onVideoFrame(sid: String, data: ByteArray) {
        if (sid != activeSid) return
        lastVideoDecodedAtMs = System.currentTimeMillis()
        if (!loggedFirstFrame) {
            loggedFirstFrame = true
            Log.i(TAG, "First video frame received: sid=$sid bytes=${data.size}")
        }
        if (sid == activeSid || activeSid.isEmpty()) decoder.submitAnnexB(data)
    }

    override fun onControlMessage(sid: String, json: String) {
        if (sid != activeSid && activeSid.isNotEmpty()) return
        val obj = runCatching { JSONObject(json) }.getOrNull() ?: return
        when (obj.optString("type")) {
            "auth_success" -> {
                remoteRole = obj.optInt("role", 1)
                authPanel.visibility = View.GONE
                val server = SecureStore.loadSettings(this).serverUrl
                SecureStore.saveComputer(
                    this,
                    SecureStore.SavedComputer(
                        server = server,
                        id = targetId,
                        password = usedPassword,
                        lastConnected = System.currentTimeMillis()
                    )
                )
                updateRoleHeader()
            }
            "init" -> {
                if (obj.has("role")) remoteRole = obj.optInt("role", remoteRole.coerceAtLeast(1))
                myControlId = obj.optString("id", myControlId)
                authPanel.visibility = View.GONE
                val monitors = obj.optJSONArray("monitors") ?: JSONArray()
                monitorCount = monitors.length().coerceAtLeast(1)
                val prevMonitor = currentMonitor
                currentMonitor = obj.optInt("current", obj.optInt("currentMonitor", 0))
                btnMonitor.visibility = if (monitorCount > 1 && remoteRole >= 2) View.VISIBLE else View.GONE
                cursorView.updateCursor(cursorX.toFloat(), cursorY.toFloat(), inputMode == InputMode.TRACKPAD && remoteRole >= 2)
                if (currentMonitor != prevMonitor) {
                    decoder.reset(requestKey = true)
                }
                if (remoteRole >= 2 && activeSid.isNotEmpty()) {
                    if (!clipAttached) {
                        clipAttached = NanoDeskCore.clipAttach(activeSid, !localHostActive) == 0
                    }
                    if (clipAttached) {
                        NanoDeskCore.clipSetAuto(activeSid, true, !localHostActive)
                    }
                }
                updateRoleHeader()
            }
            "session_chat" -> {
                val msg = obj.optString("text", "")
                if (msg.isNotEmpty() && remoteRole > 0) {
                    appendChatLine("遠端：$msg")
                    chatPanel.visibility = View.VISIBLE
                }
            }
            "control_state" -> {
                val ctrlId = obj.optString("controller_id", "")
                localHostActive = obj.optBoolean("local_active", false)
                hasControl = myControlId.isNotEmpty() && ctrlId == myControlId && !localHostActive
                btnControlToggle.setText(if (hasControl) R.string.btn_control_release else R.string.btn_control_take)
                if (clipAttached && activeSid.isNotEmpty()) {
                    NanoDeskCore.clipSetAuto(activeSid, remoteRole >= 2, remoteRole >= 2 && !localHostActive)
                }
                updateRoleHeader()
            }
            "members_update" -> {
                val arr = obj.optJSONArray("members") ?: JSONArray()
                val lines = ArrayList<String>()
                for (i in 0 until arr.length()) {
                    val m = arr.getJSONObject(i)
                    val ctrl = if (m.optBoolean("is_controller", false)) "（主控）" else ""
                    lines.add("${m.optString("name")} — ${m.optString("role_name")}$ctrl")
                }
                membersSummary = lines.joinToString("\n")
            }
            "laser_pointer" -> {
                val x = obj.optDouble("x", -1.0)
                val y = obj.optDouble("y", -1.0)
                val name = obj.optString("name", "")
                val colorStr = obj.optString("color", "#FF3B30")
                if (x in 0.0..1.0 && y in 0.0..1.0) {
                    laserView.updatePointer(x.toFloat(), y.toFloat(), name, colorStr)
                }
            }
            "auth_fail" -> {
                val msg = obj.optString("message", "Authorization failed")
                usedPassword = ""
                authPanel.visibility = View.VISIBLE
                tvAuthHint.text = msg
                setStatusText(msg)
            }
            "control_denied", "operation_error" -> setStatusText(obj.optString("message", obj.optString("type")))
            "clip_ready", "clip_push", "clip_ack", "clip_nack" -> {
                val sid = activeSid
                if (sid.isNotEmpty() && remoteRole >= 2) {
                    if (!clipAttached) {
                        clipAttached = NanoDeskCore.clipAttach(sid, !localHostActive) == 0
                    }
                    NanoDeskCore.clipHandle(sid, json)
                    if (obj.optString("type") == "clip_push") {
                        val b64 = obj.optJSONObject("batch")?.optString("UnicodeText", "") ?: ""
                        if (b64.isNotEmpty()) {
                            setStatusText("已同步遠端剪貼簿")
                        }
                    }
                }
            }
        }
    }

    private fun updateRoleHeader() {
        val roleLabel = when (remoteRole) {
            1 -> getString(R.string.role_view)
            2 -> getString(R.string.role_standard)
            3 -> getString(R.string.role_admin)
            else -> getString(R.string.role_none)
        }
        val ctrlHint = when {
            localHostActive -> " · 本機操作中"
            hasControl -> " · 主控中"
            else -> ""
        }
        setStatusText("$targetId · $roleLabel$ctrlHint")
    }

    override fun onEvent(kind: String, session: String, text: String) {
        when (kind) {
            "open" -> if (text == targetId && activeSid.isEmpty()) {
                activeSid = session
                setStatusText(getString(R.string.viewer_channel_ready))
            }
            "ready" -> if (session == activeSid) {
                if (pendingPassword.isNotEmpty()) {
                    submitPasswordLogin(pendingPassword)
                    pendingPassword = ""
                } else {
                    authPanel.visibility = View.VISIBLE
                    tvAuthHint.setText(R.string.viewer_auth_hint)
                    setStatusText(getString(R.string.viewer_channel_ready))
                }
            }
            "chat" -> if (session == activeSid) {
                appendChatLine("遠端：$text")
                chatPanel.visibility = View.VISIBLE
            }
            "video_open" -> if (session == activeSid) {
                videoSessionGen = text.toLongOrNull() ?: 0L
                lastVideoDecodedAtMs = System.currentTimeMillis()
                mainHandler.removeCallbacks(videoWatchdog)
                mainHandler.postDelayed(videoWatchdog, 2500L)
                Log.i(TAG, "video_open gen=$videoSessionGen")
            }
            "video_reset" -> if (session == activeSid) {
                val parts = text.split("|")
                videoSessionGen = parts.getOrNull(0)?.toLongOrNull() ?: videoSessionGen
                videoEpoch = parts.getOrNull(1)?.toLongOrNull() ?: videoEpoch
                lastVideoDecodedAtMs = System.currentTimeMillis()
                decoder.reset(requestKey = true)
            }
            "closed" -> if (session == activeSid) {
                mainHandler.removeCallbacks(videoWatchdog)
                cursorView.updateCursor(0f, 0f, false)
                setStatusText("遠端連線已結束：$text")
                activeSid = ""
            }
            "file_status" -> if (session == activeSid) setStatusText("傳檔：$text")
            "signal_error", "connect_error" -> {
                setStatusText("連線錯誤：$text")
                Log.w(TAG, "[$kind] $text")
            }
        }
    }

    /** 協同指示筆（雷射筆）覆蓋圖層 */
    private class LaserOverlayView(context: Context) : View(context) {
        private var nx = -1f
        private var ny = -1f
        private var label = ""
        private var dotColor = Color.RED
        private val paint = Paint(Paint.ANTI_ALIAS_FLAG)
        private val textPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.WHITE
            textSize = 28f
            setShadowLayer(4f, 0f, 1f, Color.BLACK)
        }
        private val clearTask = Runnable { nx = -1f; ny = -1f; invalidate() }

        fun updatePointer(x: Float, y: Float, name: String, hexColor: String) {
            nx = x
            ny = y
            label = name
            dotColor = runCatching { Color.parseColor(hexColor) }.getOrDefault(Color.RED)
            removeCallbacks(clearTask)
            postDelayed(clearTask, 1500L)
            invalidate()
        }

        override fun onDraw(canvas: Canvas) {
            super.onDraw(canvas)
            if (nx < 0f || ny < 0f) return
            val px = nx * width
            val py = ny * height
            paint.color = Color.argb(90, Color.red(dotColor), Color.green(dotColor), Color.blue(dotColor))
            canvas.drawCircle(px, py, 24f, paint)
            paint.color = dotColor
            canvas.drawCircle(px, py, 10f, paint)
            if (label.isNotEmpty()) {
                canvas.drawText(label, px + 18f, py + 10f, textPaint)
            }
        }
    }

    /** 觸控板模式遠端滑鼠游標覆蓋圖層（與畫布共享縮放／平移／旋轉變換） */
    private class CursorOverlayView(context: Context) : View(context) {
        private var nx = 0.5f
        private var ny = 0.5f
        private var show = false
        private val fillPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.WHITE
            style = Paint.Style.FILL
        }
        private val strokePaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.BLACK
            style = Paint.Style.STROKE
            strokeWidth = 3f
            strokeJoin = Paint.Join.ROUND
        }
        private val arrow = android.graphics.Path()

        fun updateCursor(x: Float, y: Float, visible: Boolean) {
            nx = x.coerceIn(0f, 1f)
            ny = y.coerceIn(0f, 1f)
            show = visible
            invalidate()
        }

        override fun onDraw(canvas: Canvas) {
            super.onDraw(canvas)
            if (!show || width <= 0 || height <= 0) return
            val px = nx * width
            val py = ny * height
            val s = 26f
            arrow.reset()
            arrow.moveTo(px, py)
            arrow.lineTo(px, py + s)
            arrow.lineTo(px + s * 0.28f, py + s * 0.72f)
            arrow.lineTo(px + s * 0.52f, py + s * 1.15f)
            arrow.lineTo(px + s * 0.68f, py + s * 1.07f)
            arrow.lineTo(px + s * 0.44f, py + s * 0.64f)
            arrow.lineTo(px + s * 0.76f, py + s * 0.64f)
            arrow.close()
            canvas.drawPath(arrow, fillPaint)
            canvas.drawPath(arrow, strokePaint)
        }
    }
}
