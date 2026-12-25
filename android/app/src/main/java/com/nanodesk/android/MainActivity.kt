package com.nanodesk.android

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.app.UiModeManager
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.media.projection.MediaProjectionManager
import android.os.Build
import android.os.Bundle
import android.text.InputType
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.WindowInsets
import android.widget.Button
import android.widget.EditText
import android.widget.ImageButton
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import org.json.JSONArray

/**
 * NanoDesk Android 主畫面（單一首頁＋右上角設定入口，對齊 Windows APP 產品邏輯）。
 * 啟動後若已設定伺服器即自動註冊與背景重連，無工程測試用連線／停止按鈕。
 */
class MainActivity : Activity(), NanoDeskCore.Listener {

    companion object {
        private const val REQ_MEDIA_PROJECTION = 2001
        private const val REQ_POST_NOTIFICATIONS = 2002
        private const val REQ_RECORD_AUDIO = 2003
        private const val REQ_SETTINGS = 2004

        private val sharedLogs = ArrayList<String>()
        private var cachedDeviceId = ""
        private var cachedStatusText = ""
        private var cachedStatusOnline = false
        @Volatile private var clipListenerRegistered = false

        @Synchronized
        fun appendSharedLog(line: String) {
            Log.i("NanoDeskUI", line)
            sharedLogs.add(line)
            if (sharedLogs.size > 80) sharedLogs.removeAt(0)
        }

        @Synchronized
        fun clearLogs() {
            sharedLogs.clear()
        }

        @Synchronized
        fun getLogsText(): String = sharedLogs.joinToString("\n")
    }

    private lateinit var topBar: LinearLayout
    private lateinit var homeScroll: ScrollView
    private lateinit var statusBadge: TextView
    private lateinit var btnOpenSettings: ImageButton

    private lateinit var etRemoteId: EditText
    private lateinit var btnRemoteConnect: Button
    private lateinit var tvDeviceId: TextView
    private lateinit var btnCopyId: Button
    private lateinit var tvConnStats: TextView
    private lateinit var tvCaptureStatus: TextView
    private lateinit var btnShareScreen: Button
    private lateinit var tvHistoryEmpty: TextView
    private lateinit var historyListContainer: LinearLayout

    private var coreStarted = false
    private var inboundCount = 0
    private var outboundCount = 0
    private var lastAppliedTheme = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        val savedSettings = SecureStore.loadSettings(this)
        lastAppliedTheme = savedSettings.themeMode
        applyThemePreference(savedSettings.themeMode)
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        bindViews()
        setupEdgeToEdgeInsets()
        setupListeners()

        NanoDeskCore.addListener(this)
        ScreenCaptureService.onCaptureStateChanged = { active, msg ->
            runOnUiThread { updateCaptureUi(active, msg) }
        }

        coreStarted = NanoDeskCore.getState() != 0
        if (coreStarted) {
            if (cachedDeviceId.isNotEmpty()) tvDeviceId.text = cachedDeviceId
            if (cachedStatusText.isNotEmpty()) {
                setStatusBadge(cachedStatusText, isError = false, isOnline = cachedStatusOnline)
            }
        }
        applyIntentPrefill(intent)
        appendSharedLog("JNI Core Version: ${NanoDeskCore.version()}")
        requestNotificationPermissionIfNeeded()

        ensureCoreRunning(forceRestart = false)
    }

    override fun onResume() {
        super.onResume()
        val s = SecureStore.loadSettings(this)
        if (s.themeMode != lastAppliedTheme) {
            recreate()
            return
        }
        updateCaptureUi(
            ScreenCaptureService.isCapturing,
            if (ScreenCaptureService.isCapturing) getString(R.string.status_online) else ""
        )
        refreshHistoryList()
        refreshConnStats()
    }

    override fun onDestroy() {
        NanoDeskCore.removeListener(this)
        ScreenCaptureService.onCaptureStateChanged = null
        super.onDestroy()
    }

    private fun bindViews() {
        topBar = findViewById(R.id.topBar)
        homeScroll = findViewById(R.id.homeScroll)
        statusBadge = findViewById(R.id.statusBadge)
        btnOpenSettings = findViewById(R.id.btnOpenSettings)

        etRemoteId = findViewById(R.id.etRemoteId)
        btnRemoteConnect = findViewById(R.id.btnRemoteConnect)
        tvDeviceId = findViewById(R.id.tvDeviceId)
        btnCopyId = findViewById(R.id.btnCopyId)
        tvConnStats = findViewById(R.id.tvConnStats)
        tvCaptureStatus = findViewById(R.id.tvCaptureStatus)
        btnShareScreen = findViewById(R.id.btnShareScreen)
        tvHistoryEmpty = findViewById(R.id.tvHistoryEmpty)
        historyListContainer = findViewById(R.id.historyListContainer)
    }

    private fun setupEdgeToEdgeInsets() {
        val root = findViewById<View>(R.id.rootLayout)
        val dp16 = (16 * resources.displayMetrics.density).toInt()
        val dp10 = (10 * resources.displayMetrics.density).toInt()
        root.setOnApplyWindowInsetsListener { _, insets ->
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
            topBar.setPadding(dp16 + left, dp10 + top, dp16 + right, dp10)
            homeScroll.setPadding(left, 0, right, bottom)
            insets
        }
    }

    private fun setupListeners() {
        btnOpenSettings.setOnClickListener {
            @Suppress("DEPRECATION")
            startActivityForResult(Intent(this, SettingsActivity::class.java), REQ_SETTINGS)
        }
        btnCopyId.setOnClickListener {
            val idText = tvDeviceId.text.toString().trim()
            if (idText.length == 10 && idText.all { it.isDigit() }) {
                val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                cm.setPrimaryClip(ClipData.newPlainText("NanoDesk ID", idText))
                Toast.makeText(this, R.string.copied_toast, Toast.LENGTH_SHORT).show()
            }
        }
        btnRemoteConnect.setOnClickListener {
            val tid = etRemoteId.text.toString().replace(" ", "").replace("-", "").trim()
            openViewer(tid, "")
        }
        btnShareScreen.setOnClickListener { toggleCapture() }
        tvConnStats.setOnClickListener { showInboundSessionsDialog() }
    }

    private fun applyIntentPrefill(intent: Intent?) {
        intent ?: return
        val srv = intent.getStringExtra("prefill_server")
        val caPath = intent.getStringExtra("prefill_ca_path")
        if (srv != null || caPath != null) {
            val cur = SecureStore.loadSettings(this)
            val caText = caPath?.let { path -> runCatching { java.io.File(path).readText().trim() }.getOrNull() }
            SecureStore.saveSettings(
                this,
                cur.copy(
                    serverUrl = srv ?: cur.serverUrl,
                    caPem = caText ?: cur.caPem
                )
            )
        }
    }

    /**
     * 沿用 Windows APP 自動啟動與背景重連邏輯：只要伺服器設定完成即自動初始化並維持背景連線。
     */
    private fun ensureCoreRunning(forceRestart: Boolean) {
        val s = SecureStore.loadSettings(this)
        if (s.serverUrl.isBlank()) {
            setStatusBadge(getString(R.string.status_unconfigured), isError = false)
            return
        }

        NanoDeskCore.setHostPasswords(s.viewPassword, s.standardPassword, s.adminPassword)
        val alreadyRunning = coreStarted || NanoDeskCore.getState() != 0
        if (alreadyRunning && !forceRestart) {
            coreStarted = true
            return
        }
        if (alreadyRunning) {
            NanoDeskCore.shutdown()
            coreStarted = false
        }

        val savedPriv = SecureStore.loadPrivateKey(this)
        val receiveDir = java.io.File(filesDir, "received").apply { mkdirs() }
        NanoDeskCore.setReceiveDir(receiveDir.absolutePath)
        registerAndroidClipboardHandler()

        val rc = NanoDeskCore.init(s.serverUrl, s.caPem, s.accessKey, savedPriv)
        if (rc != 0) {
            val err = NanoDeskCore.lastError()
            setStatusBadge(getString(R.string.status_offline), isError = true)
            appendSharedLog("ND_Init failed ($rc): $err")
            return
        }
        if (savedPriv == null) {
            NanoDeskCore.getPrivateKey()?.let { SecureStore.savePrivateKey(this, it) }
        }
        val startRc = NanoDeskCore.start()
        if (startRc != 0) {
            val err = NanoDeskCore.lastError()
            setStatusBadge(getString(R.string.status_offline), isError = true)
            appendSharedLog("ND_Start failed ($startRc): $err")
            return
        }
        coreStarted = true
        setStatusBadge(getString(R.string.status_connecting), isError = false)
        appendSharedLog("Go Core 已自動啟動並連線伺服器")
    }

    private var lastRemoteClipText = ""
    private var lastRemoteClipAtMs = 0L

    private fun registerAndroidClipboardHandler() {
        val appCtx = applicationContext
        val cm = appCtx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val mainHandler = android.os.Handler(android.os.Looper.getMainLooper())

        NanoDeskCore.setClipboardCapabilities(android.os.Build.VERSION.SDK_INT < 29)
        NanoDeskCore.setClipboardHandler(object : NanoDeskCore.ClipboardHandler {
            override fun readText(): String? {
                val latch = java.util.concurrent.CountDownLatch(1)
                var result: String? = ""
                mainHandler.post {
                    runCatching {
                        val clip = cm.primaryClip
                        if (clip == null) {
                            // API 29+ 無焦點背景讀取時 primaryClip 可能為 null；以 null 回傳 JNI -1 (ErrRestricted)
                            result = if (android.os.Build.VERSION.SDK_INT >= 29 && !cm.hasPrimaryClip()) null else ""
                        } else {
                            result = clip.getItemAt(0)?.coerceToText(appCtx)?.toString() ?: ""
                        }
                    }.onFailure {
                        result = null
                    }
                    latch.countDown()
                }
                latch.await(300, java.util.concurrent.TimeUnit.MILLISECONDS)
                return result
            }

            override fun writeText(text: String): Boolean {
                val latch = java.util.concurrent.CountDownLatch(1)
                var ok = false
                mainHandler.post {
                    runCatching {
                        lastRemoteClipText = text
                        lastRemoteClipAtMs = android.os.SystemClock.uptimeMillis()
                        cm.setPrimaryClip(ClipData.newPlainText("NanoDeskRemote", text))
                        ok = true
                    }
                    latch.countDown()
                }
                latch.await(300, java.util.concurrent.TimeUnit.MILLISECONDS)
                return ok
            }
        })

        mainHandler.post {
            if (!clipListenerRegistered) {
                clipListenerRegistered = true
                cm.addPrimaryClipChangedListener {
                    runCatching {
                        val clip = cm.primaryClip
                        val label = clip?.description?.label?.toString()
                        val txt = clip?.getItemAt(0)?.coerceToText(appCtx)?.toString() ?: ""
                        // 僅吸收 NanoDeskRemote 寫入所觸發之單次或多次非同步回呼；其他 App 複製同內容仍照常通知
                        if (label == "NanoDeskRemote" && txt == lastRemoteClipText &&
                            android.os.SystemClock.uptimeMillis() - lastRemoteClipAtMs < 1000L) {
                            return@runCatching
                        }
                        NanoDeskCore.notifyClipboardChanged()
                    }
                }
            }
        }
    }

    private fun openViewer(tid: String, savedPassword: String) {
        val s = SecureStore.loadSettings(this)
        if (s.serverUrl.isBlank() || (!coreStarted && NanoDeskCore.getState() == 0)) {
            Toast.makeText(this, R.string.err_server_first, Toast.LENGTH_SHORT).show()
            return
        }
        if (tid.length != 10 || !tid.all { it.isDigit() }) {
            Toast.makeText(this, R.string.err_invalid_id, Toast.LENGTH_SHORT).show()
            return
        }
        startActivity(Intent(this, ViewerActivity::class.java).apply {
            putExtra(ViewerActivity.EXTRA_TARGET_ID, tid)
            putExtra(ViewerActivity.EXTRA_PASSWORD, savedPassword)
        })
    }

    private fun refreshHistoryList() {
        val server = SecureStore.loadSettings(this).serverUrl
        val items = SecureStore.loadHistory(this, server)
        historyListContainer.removeAllViews()
        if (items.isEmpty()) {
            tvHistoryEmpty.visibility = View.VISIBLE
            return
        }
        tvHistoryEmpty.visibility = View.GONE
        val d = resources.displayMetrics.density
        val padV = (10 * d).toInt()
        val padH = (12 * d).toInt()
        val marginB = (8 * d).toInt()

        for (item in items) {
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                setBackgroundResource(R.drawable.bg_input)
                setPadding(padH, padV, padH, padV)
                layoutParams = LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT
                ).apply { bottomMargin = marginB }
                setOnClickListener { openViewer(item.id, item.password) }
            }

            val infoCol = LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
            }
            val title = TextView(this).apply {
                text = if (item.name.isNotEmpty()) "${item.name} (${item.id})" else item.id
                textSize = 14f
                setTextColor(getColor(R.color.nd_ink))
            }
            val sub = TextView(this).apply {
                text = if (item.password.isNotEmpty()) getString(R.string.recent_saved_pwd) else getString(R.string.recent_manual_auth)
                textSize = 12f
                setTextColor(getColor(R.color.nd_muted))
            }
            infoCol.addView(title)
            infoCol.addView(sub)

            val btnEdit = Button(this).apply {
                text = getString(R.string.action_edit)
                textSize = 12f
                isAllCaps = false
                setBackgroundResource(R.drawable.bg_btn_secondary)
                setTextColor(getColor(R.color.nd_ink))
                minWidth = 0
                minimumWidth = 0
                setPadding((10 * d).toInt(), 0, (10 * d).toInt(), 0)
                layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, (34 * d).toInt())
                setOnClickListener { showEditHistoryDialog(server, item) }
            }
            row.addView(infoCol)
            row.addView(btnEdit)
            historyListContainer.addView(row)
        }
    }

    private fun showEditHistoryDialog(server: String, item: SecureStore.SavedComputer) {
        val wrap = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            val p = (16 * resources.displayMetrics.density).toInt()
            setPadding(p, p / 2, p, 0)
        }
        val etName = EditText(this).apply {
            setText(item.name)
            hint = getString(R.string.hint_computer_name)
            isSingleLine = true
        }
        val etPwd = EditText(this).apply {
            setText(item.password)
            hint = getString(R.string.hint_saved_pwd)
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
            isSingleLine = true
        }
        wrap.addView(etName)
        wrap.addView(etPwd)

        AlertDialog.Builder(this)
            .setTitle("${getString(R.string.edit_computer_title)} · ${item.id}")
            .setView(wrap)
            .setPositiveButton(R.string.btn_save) { _, _ ->
                SecureStore.updateComputer(this, server, item.id, etName.text.toString(), etPwd.text.toString())
                refreshHistoryList()
            }
            .setNeutralButton(R.string.action_delete) { _, _ ->
                SecureStore.removeComputer(this, server, item.id)
                refreshHistoryList()
            }
            .setNegativeButton(R.string.btn_cancel, null)
            .show()
    }

    private fun showInboundSessionsDialog() {
        val raw = NanoDeskCore.getInboundSessionsJson()
        val arr = runCatching { JSONArray(raw) }.getOrNull() ?: JSONArray()
        if (arr.length() == 0) {
            Toast.makeText(this, R.string.conn_stats_idle, Toast.LENGTH_SHORT).show()
            return
        }
        val labels = Array(arr.length()) { i ->
            val o = arr.getJSONObject(i)
            val dev = o.optString("Device", "")
            val role = o.optString("Role", "")
            val ctrl = if (o.optBoolean("Controller", false)) " (主控)" else ""
            "$dev — $role$ctrl"
        }
        AlertDialog.Builder(this)
            .setTitle(getString(R.string.conn_stats_fmt, inboundCount, outboundCount))
            .setItems(labels) { _, idx ->
                val sid = arr.getJSONObject(idx).optString("Session", "")
                if (sid.isNotEmpty()) {
                    NanoDeskCore.disconnect(sid)
                    appendSharedLog("已中斷連入工作階段: $sid")
                }
            }
            .setNegativeButton(R.string.btn_cancel, null)
            .show()
    }

    private fun refreshConnStats() {
        if (inboundCount == 0 && outboundCount == 0) {
            tvConnStats.setText(R.string.conn_stats_idle)
        } else {
            tvConnStats.text = getString(R.string.conn_stats_fmt, inboundCount, outboundCount)
        }
    }

    private fun toggleCapture() {
        if (ScreenCaptureService.isCapturing) {
            startService(Intent(this, ScreenCaptureService::class.java).apply {
                action = ScreenCaptureService.ACTION_STOP
            })
            return
        }
        if (AudioController.isPlaybackCaptureSupported() &&
            checkSelfPermission(Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.RECORD_AUDIO), REQ_RECORD_AUDIO)
        }
        val mgr = getSystemService(Context.MEDIA_PROJECTION_SERVICE) as MediaProjectionManager
        @Suppress("DEPRECATION")
        startActivityForResult(mgr.createScreenCaptureIntent(), REQ_MEDIA_PROJECTION)
    }

    @Deprecated("使用原生 Activity.onActivityResult 避免額外 AndroidX 相依性")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        when (requestCode) {
            REQ_MEDIA_PROJECTION -> {
                if (resultCode == RESULT_OK && data != null) {
                    val svcIntent = Intent(this, ScreenCaptureService::class.java).apply {
                        action = ScreenCaptureService.ACTION_START
                        putExtra(ScreenCaptureService.EXTRA_RESULT_CODE, resultCode)
                        putExtra(ScreenCaptureService.EXTRA_RESULT_DATA, data)
                    }
                    startForegroundService(svcIntent)
                } else {
                    updateCaptureUi(false, "")
                }
            }
            REQ_SETTINGS -> {
                val coreChanged = data?.getBooleanExtra(SettingsActivity.EXTRA_CORE_CHANGED, false) ?: false
                val pwdsChanged = data?.getBooleanExtra(SettingsActivity.EXTRA_PWDS_CHANGED, false) ?: false
                if (coreChanged) {
                    ensureCoreRunning(forceRestart = true)
                } else if (pwdsChanged) {
                    val s = SecureStore.loadSettings(this)
                    NanoDeskCore.setHostPasswords(s.viewPassword, s.standardPassword, s.adminPassword)
                    if (!coreStarted && s.serverUrl.isNotBlank()) {
                        ensureCoreRunning(forceRestart = false)
                    }
                }
            }
        }
    }

    private fun requestNotificationPermissionIfNeeded() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_POST_NOTIFICATIONS)
            }
        }
    }

    override fun onEvent(kind: String, session: String, text: String) {
        when (kind) {
            "id" -> {
                cachedDeviceId = text
                tvDeviceId.text = text
                appendSharedLog("已註冊 ID: $text")
            }
            "status" -> {
                val online = text.contains("online", true) || text.contains("線上")
                cachedStatusText = text
                cachedStatusOnline = online
                setStatusBadge(text, isError = false, isOnline = online)
                appendSharedLog("狀態: $text")
            }
            "inbound" -> {
                inboundCount = text.toIntOrNull() ?: 0
                refreshConnStats()
            }
            "open" -> {
                outboundCount++
                refreshConnStats()
                appendSharedLog("[open] $session $text".trim())
            }
            "closed" -> {
                if (outboundCount > 0) outboundCount--
                refreshConnStats()
                appendSharedLog("[closed] $session $text".trim())
            }
            "peer_status", "ready", "error", "signal_error", "connect_error", "file_status", "chat" -> {
                appendSharedLog("[$kind] $session $text".trim())
            }
            "approval" -> {
                val parts = text.split("|")
                val reqId = parts.getOrNull(0) ?: ""
                val remoteId = parts.getOrNull(1) ?: ""
                val remoteIp = parts.getOrNull(2) ?: ""
                showApprovalDialog(session, reqId, remoteId, remoteIp)
            }
        }
    }

    /**
     * 對齊 Windows APP NDApproval 對話框：提供四種選項（僅觀看、一般控制、完全控制、拒絕）。
     */
    private fun showApprovalDialog(sid: String, reqId: String, remoteId: String, remoteIp: String) {
        val options = arrayOf(
            getString(R.string.approval_view),
            getString(R.string.approval_standard),
            getString(R.string.approval_admin),
            getString(R.string.approval_reject)
        )
        AlertDialog.Builder(this)
            .setTitle(R.string.approval_title)
            .setItems(options) { _, which ->
                val role = when (which) {
                    0 -> 1
                    1 -> 2
                    2 -> 3
                    else -> 0
                }
                NanoDeskCore.approveSession(sid, reqId, role)
                appendSharedLog("授權回應 $remoteId role=$role ($sid)")
            }
            .setCancelable(false)
            .show()
    }

    private fun setStatusBadge(text: String, isError: Boolean, isOnline: Boolean = false) {
        statusBadge.text = text
        when {
            isError -> {
                statusBadge.setTextColor(getColor(R.color.nd_danger))
                statusBadge.background.setTint(getColor(R.color.nd_danger_tint))
            }
            isOnline -> {
                statusBadge.setTextColor(getColor(R.color.nd_success))
                statusBadge.background.setTint(getColor(R.color.nd_success_tint))
            }
            else -> {
                statusBadge.setTextColor(getColor(R.color.nd_blue))
                statusBadge.background.setTint(getColor(R.color.nd_blue_tint))
            }
        }
    }

    private fun updateCaptureUi(active: Boolean, msg: String) {
        if (active) {
            tvCaptureStatus.text = getString(R.string.capture_active, msg.ifEmpty { "H.264" })
            tvCaptureStatus.setTextColor(getColor(R.color.nd_success))
            btnShareScreen.setText(R.string.btn_stop_share)
            btnShareScreen.setBackgroundResource(R.drawable.bg_btn_danger)
            btnShareScreen.setTextColor(getColor(R.color.nd_danger))
        } else {
            tvCaptureStatus.text = getString(R.string.capture_idle)
            tvCaptureStatus.setTextColor(getColor(R.color.nd_ink))
            btnShareScreen.setText(R.string.btn_start_share)
            btnShareScreen.setBackgroundResource(R.drawable.bg_btn_secondary)
            btnShareScreen.setTextColor(getColor(R.color.nd_blue))
        }
    }

    @Suppress("DEPRECATION")
    private fun applyThemePreference(mode: Int) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val umm = getSystemService(UiModeManager::class.java)
            val nightMode = when (mode) {
                1 -> UiModeManager.MODE_NIGHT_NO
                2 -> UiModeManager.MODE_NIGHT_YES
                else -> UiModeManager.MODE_NIGHT_AUTO
            }
            umm?.setApplicationNightMode(nightMode)
        } else if (mode == 1 || mode == 2) {
            val cfg = Configuration(resources.configuration)
            val flag = if (mode == 2) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
            cfg.uiMode = (cfg.uiMode and Configuration.UI_MODE_NIGHT_MASK.inv()) or flag
            resources.updateConfiguration(cfg, resources.displayMetrics)
        }
    }
}
