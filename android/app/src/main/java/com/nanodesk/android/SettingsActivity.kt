package com.nanodesk.android

import android.app.Activity
import android.app.AlertDialog
import android.app.UiModeManager
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.WindowInsets
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.RadioButton
import android.widget.RadioGroup
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast

/**
 * NanoDesk 設定頁面（對應 Windows APP 右上角齒輪設定視窗）。
 * 涵蓋一般／主題／預設模式、連線與伺服器（含 TLS 憑證匯入／檢視／清除）、
 * 安全與授權（三級密碼＋無障礙）、音訊與檔案管理、關於與診斷。
 */
class SettingsActivity : Activity() {

    companion object {
        private const val REQ_IMPORT_PEM = 4001
        private const val REQ_SCAN_QR = 4002
        private const val REQ_IMPORT_PROFILE = 4003
        private const val REQ_EXPORT_PROFILE = 4004
        const val EXTRA_CORE_CHANGED = "core_changed"
        const val EXTRA_PWDS_CHANGED = "pwds_changed"
    }

    private lateinit var settingsTopBar: LinearLayout
    private lateinit var settingsScroll: ScrollView
    private lateinit var btnSettingsBack: Button
    private lateinit var btnSaveSettings: Button

    private lateinit var rgTheme: RadioGroup
    private lateinit var rbThemeSystem: RadioButton
    private lateinit var rbThemeLight: RadioButton
    private lateinit var rbThemeDark: RadioButton
    private lateinit var rgInputMode: RadioGroup
    private lateinit var rbModeDirect: RadioButton
    private lateinit var rbModeTrackpad: RadioButton

    private lateinit var etServer: EditText
    private lateinit var etAccessKey: EditText
    private lateinit var tvTlsStatus: TextView
    private lateinit var btnTlsImport: Button
    private lateinit var btnTlsView: Button
    private lateinit var btnTlsClear: Button
    private lateinit var btnScanQrImport: Button
    private lateinit var btnImportProfile: Button
    private lateinit var btnExportProfile: Button
    private lateinit var cbExportIncludeKey: CheckBox

    private lateinit var etPwdView: EditText
    private lateinit var etPwdStandard: EditText
    private lateinit var etPwdAdmin: EditText
    private lateinit var tvAccessibilityStatus: TextView
    private lateinit var btnAccessibilityGuide: Button

    private lateinit var tvAudioCaptureStatus: TextView
    private lateinit var tvReceivedFiles: TextView
    private lateinit var btnClearReceived: Button

    private lateinit var tvDiagSummary: TextView
    private lateinit var btnClearLog: Button
    private lateinit var btnCopyLog: Button
    private lateinit var tvDiagLog: TextView

    private lateinit var initialSettings: SecureStore.AppSettings
    private var currentCaPem: String = ""
    private var suppressPrefCallbacks = false
    private var pendingExportJson: String = ""

    override fun onCreate(savedInstanceState: Bundle?) {
        initialSettings = SecureStore.loadSettings(this)
        currentCaPem = initialSettings.caPem
        applyThemePreference(initialSettings.themeMode)
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_settings)

        bindViews()
        setupEdgeToEdgeInsets()
        loadIntoUi(initialSettings)
        setupListeners()
    }

    override fun onResume() {
        super.onResume()
        updateA11yStatus()
        refreshAudioAndFiles()
        refreshDiag()
    }

    private fun bindViews() {
        settingsTopBar = findViewById(R.id.settingsTopBar)
        settingsScroll = findViewById(R.id.settingsScroll)
        btnSettingsBack = findViewById(R.id.btnSettingsBack)
        btnSaveSettings = findViewById(R.id.btnSaveSettings)

        rgTheme = findViewById(R.id.rgTheme)
        rbThemeSystem = findViewById(R.id.rbThemeSystem)
        rbThemeLight = findViewById(R.id.rbThemeLight)
        rbThemeDark = findViewById(R.id.rbThemeDark)
        rgInputMode = findViewById(R.id.rgInputMode)
        rbModeDirect = findViewById(R.id.rbModeDirect)
        rbModeTrackpad = findViewById(R.id.rbModeTrackpad)

        etServer = findViewById(R.id.etServer)
        etAccessKey = findViewById(R.id.etAccessKey)
        tvTlsStatus = findViewById(R.id.tvTlsStatus)
        btnTlsImport = findViewById(R.id.btnTlsImport)
        btnTlsView = findViewById(R.id.btnTlsView)
        btnTlsClear = findViewById(R.id.btnTlsClear)
        btnScanQrImport = findViewById(R.id.btnScanQrImport)
        btnImportProfile = findViewById(R.id.btnImportProfile)
        btnExportProfile = findViewById(R.id.btnExportProfile)
        cbExportIncludeKey = findViewById(R.id.cbExportIncludeKey)

        etPwdView = findViewById(R.id.etPwdView)
        etPwdStandard = findViewById(R.id.etPwdStandard)
        etPwdAdmin = findViewById(R.id.etPwdAdmin)
        tvAccessibilityStatus = findViewById(R.id.tvAccessibilityStatus)
        btnAccessibilityGuide = findViewById(R.id.btnAccessibilityGuide)

        tvAudioCaptureStatus = findViewById(R.id.tvAudioCaptureStatus)
        tvReceivedFiles = findViewById(R.id.tvReceivedFiles)
        btnClearReceived = findViewById(R.id.btnClearReceived)

        tvDiagSummary = findViewById(R.id.tvDiagSummary)
        btnClearLog = findViewById(R.id.btnClearLog)
        btnCopyLog = findViewById(R.id.btnCopyLog)
        tvDiagLog = findViewById(R.id.tvDiagLog)
    }

    private fun setupEdgeToEdgeInsets() {
        val root = findViewById<android.view.View>(R.id.settingsRoot)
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
            settingsTopBar.setPadding(dp16 + left, dp10 + top, dp16 + right, dp10)
            settingsScroll.setPadding(left, 0, right, bottom)
            insets
        }
    }

    private fun loadIntoUi(s: SecureStore.AppSettings) {
        etServer.setText(s.serverUrl)
        etAccessKey.setText(s.accessKey)
        etPwdView.setText(s.viewPassword)
        etPwdStandard.setText(s.standardPassword)
        etPwdAdmin.setText(s.adminPassword)
        updateTlsStatusUi()

        suppressPrefCallbacks = true
        when (s.themeMode) {
            1 -> rbThemeLight.isChecked = true
            2 -> rbThemeDark.isChecked = true
            else -> rbThemeSystem.isChecked = true
        }
        if (s.defaultTrackpad) rbModeTrackpad.isChecked = true else rbModeDirect.isChecked = true
        suppressPrefCallbacks = false
    }

    private fun setupListeners() {
        btnSettingsBack.setOnClickListener { finish() }
        btnSaveSettings.setOnClickListener { saveAndFinish() }

        rgTheme.setOnCheckedChangeListener { _, checkedId ->
            if (suppressPrefCallbacks) return@setOnCheckedChangeListener
            val mode = when (checkedId) {
                R.id.rbThemeLight -> 1
                R.id.rbThemeDark -> 2
                else -> 0
            }
            val cur = SecureStore.loadSettings(this)
            if (cur.themeMode != mode) {
                SecureStore.saveSettings(this, cur.copy(themeMode = mode))
                applyThemePreference(mode)
                recreate()
            }
        }

        rgInputMode.setOnCheckedChangeListener { _, checkedId ->
            if (suppressPrefCallbacks) return@setOnCheckedChangeListener
            val trackpad = (checkedId == R.id.rbModeTrackpad)
            val cur = SecureStore.loadSettings(this)
            SecureStore.saveSettings(this, cur.copy(defaultTrackpad = trackpad))
        }

        btnTlsImport.setOnClickListener {
            val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = "*/*"
            }
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQ_IMPORT_PEM)
        }
        btnTlsView.setOnClickListener { showTlsEditDialog() }
        btnTlsClear.setOnClickListener {
            currentCaPem = ""
            updateTlsStatusUi()
        }
        btnScanQrImport.setOnClickListener {
            @Suppress("DEPRECATION")
            startActivityForResult(Intent(this, QrScannerActivity::class.java), REQ_SCAN_QR)
        }
        btnImportProfile.setOnClickListener {
            val intent = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = "*/*"
            }
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQ_IMPORT_PROFILE)
        }
        btnExportProfile.setOnClickListener {
            val srv = etServer.text.toString().trim()
            val key = if (cbExportIncludeKey.isChecked) etAccessKey.text.toString().trim() else ""
            val json = NanoDeskCore.exportProfileJson(srv, currentCaPem.trim(), key)
            if (json.isNullOrBlank()) {
                val err = NanoDeskCore.lastError().ifEmpty { "匯出失敗，請先設定伺服器與公開 CA 憑證" }
                Toast.makeText(this, err, Toast.LENGTH_LONG).show()
                return@setOnClickListener
            }
            pendingExportJson = json
            val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = "application/json"
                putExtra(Intent.EXTRA_TITLE, "nanodesk-profile.ndprofile")
            }
            @Suppress("DEPRECATION")
            startActivityForResult(intent, REQ_EXPORT_PROFILE)
        }

        btnAccessibilityGuide.setOnClickListener { showAccessibilityGuide() }
        btnClearReceived.setOnClickListener {
            val dir = java.io.File(filesDir, "received")
            dir.listFiles()?.forEach { it.deleteRecursively() }
            refreshAudioAndFiles()
        }
        btnClearLog.setOnClickListener {
            MainActivity.clearLogs()
            refreshDiag()
        }
        btnCopyLog.setOnClickListener {
            val text = tvDiagLog.text.toString()
            if (text.isNotEmpty()) {
                val cm = getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                cm.setPrimaryClip(ClipData.newPlainText("NanoDesk Log", text))
                Toast.makeText(this, R.string.copied_toast, Toast.LENGTH_SHORT).show()
            }
        }
    }

    @Deprecated("使用原生 Activity.onActivityResult 避免額外 AndroidX 相依性")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (resultCode != RESULT_OK) return
        when (requestCode) {
            REQ_IMPORT_PEM -> {
                val uri = data?.data ?: return
                runCatching {
                    contentResolver.openInputStream(uri)?.bufferedReader()?.use { it.readText() } ?: ""
                }.onSuccess { text ->
                    if (text.contains("BEGIN CERTIFICATE")) {
                        currentCaPem = text.trim()
                        updateTlsStatusUi()
                    } else {
                        Toast.makeText(this, "Invalid PEM certificate", Toast.LENGTH_SHORT).show()
                    }
                }
            }
            REQ_SCAN_QR -> {
                val raw = data?.getStringExtra(QrScannerActivity.EXTRA_QR_TEXT) ?: return
                handleProfilePayload(raw)
            }
            REQ_IMPORT_PROFILE -> {
                val uri = data?.data ?: return
                runCatching {
                    contentResolver.openInputStream(uri)?.bufferedReader()?.use { it.readText() } ?: ""
                }.onSuccess { text ->
                    handleProfilePayload(text)
                }
            }
            REQ_EXPORT_PROFILE -> {
                val uri = data?.data ?: return
                val payload = pendingExportJson
                pendingExportJson = ""
                if (payload.isBlank()) return
                runCatching {
                    contentResolver.openOutputStream(uri)?.bufferedWriter()?.use { it.write(payload) }
                }.onSuccess {
                    Toast.makeText(this, "已匯出連線設定檔", Toast.LENGTH_SHORT).show()
                }.onFailure {
                    Toast.makeText(this, "匯出失敗：${it.message}", Toast.LENGTH_LONG).show()
                }
            }
        }
    }

    private fun handleProfilePayload(raw: String) {
        Thread {
            val parsed = NanoDeskCore.parseProfileJson(raw)
            val err = if (parsed == null) NanoDeskCore.lastError().ifEmpty { "設定檔或 QR 格式無效" } else ""
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                if (parsed == null) {
                    AlertDialog.Builder(this)
                        .setTitle(R.string.profile_confirm_title)
                        .setMessage(err)
                        .setPositiveButton(android.R.string.ok, null)
                        .show()
                    return@runOnUiThread
                }
                val obj = org.json.JSONObject(parsed)
                val server = obj.optString("server", "")
                val caPem = obj.optString("ca_pem", "")
                val accessKey = obj.optString("access_key", "")
                val fp = obj.optString("fingerprint", "")
                val subject = obj.optString("subject", "")
                val issuer = obj.optString("issuer", "")
                val notAfter = obj.optString("not_after", "")
                val keyLine = if (accessKey.isNotEmpty()) "Access Key：已包含（將一併套用）" else "Access Key：未包含（保留原設定）"
                val msg = "伺服器：$server\n憑證主體：$subject\n簽發者：$issuer\n到期日：$notAfter\nSHA-256：$fp\n$keyLine"
                AlertDialog.Builder(this)
                    .setTitle(R.string.profile_confirm_title)
                    .setMessage(msg)
                    .setPositiveButton(R.string.btn_apply) { _, _ ->
                        etServer.setText(server)
                        currentCaPem = caPem.trim()
                        if (accessKey.isNotEmpty()) {
                            etAccessKey.setText(accessKey)
                        }
                        updateTlsStatusUi()
                        Toast.makeText(this, "已套用，請點「儲存並套用」生效", Toast.LENGTH_SHORT).show()
                    }
                    .setNegativeButton(R.string.btn_cancel, null)
                    .show()
            }
        }.start()
    }

    private fun showTlsEditDialog() {
        val input = EditText(this).apply {
            setText(currentCaPem)
            hint = getString(R.string.hint_ca_pem)
            minLines = 6
            maxLines = 10
            textSize = 12f
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.tls_dialog_title)
            .setView(input)
            .setPositiveButton(R.string.btn_save) { _, _ ->
                currentCaPem = input.text.toString().trim()
                updateTlsStatusUi()
            }
            .setNegativeButton(R.string.btn_cancel, null)
            .show()
    }

    private fun updateTlsStatusUi() {
        if (currentCaPem.isNotEmpty()) {
            val sumJson = NanoDeskCore.summarizeCaPem(currentCaPem)
            val fp = runCatching {
                if (!sumJson.isNullOrBlank()) org.json.JSONObject(sumJson).optString("fingerprint", "") else ""
            }.getOrDefault("")
            tvTlsStatus.text = if (fp.isNotEmpty()) {
                "${getString(R.string.tls_status_custom)}\nSHA-256: ${fp.take(23)}…"
            } else {
                getString(R.string.tls_status_custom)
            }
            tvTlsStatus.setTextColor(getColor(R.color.nd_blue))
        } else {
            tvTlsStatus.setText(R.string.tls_status_system)
            tvTlsStatus.setTextColor(getColor(R.color.nd_ink))
        }
    }

    private fun saveAndFinish() {
        val cur = SecureStore.loadSettings(this)
        val next = cur.copy(
            serverUrl = etServer.text.toString().trim(),
            caPem = currentCaPem.trim(),
            accessKey = etAccessKey.text.toString().trim(),
            viewPassword = etPwdView.text.toString(),
            standardPassword = etPwdStandard.text.toString(),
            adminPassword = etPwdAdmin.text.toString()
        )
        SecureStore.saveSettings(this, next)

        val coreChanged = (next.serverUrl != initialSettings.serverUrl ||
            next.caPem != initialSettings.caPem ||
            next.accessKey != initialSettings.accessKey)
        val pwdsChanged = (next.viewPassword != initialSettings.viewPassword ||
            next.standardPassword != initialSettings.standardPassword ||
            next.adminPassword != initialSettings.adminPassword)

        setResult(
            RESULT_OK,
            Intent().apply {
                putExtra(EXTRA_CORE_CHANGED, coreChanged)
                putExtra(EXTRA_PWDS_CHANGED, pwdsChanged)
            }
        )
        finish()
    }

    private fun updateA11yStatus() {
        val enabled = NanoDeskAccessibilityService.isConnected
        tvAccessibilityStatus.setText(if (enabled) R.string.a11y_enabled else R.string.a11y_disabled)
        tvAccessibilityStatus.setTextColor(getColor(if (enabled) R.color.nd_success else R.color.nd_ink))
    }

    private fun refreshAudioAndFiles() {
        tvAudioCaptureStatus.text = if (AudioController.isPlaybackCaptureSupported()) {
            getString(R.string.audio_cap_supported, Build.VERSION.SDK_INT)
        } else {
            getString(R.string.audio_cap_unsupported)
        }
        val dir = java.io.File(filesDir, "received")
        val count = dir.listFiles()?.size ?: 0
        tvReceivedFiles.text = getString(R.string.received_files_fmt, count, dir.absolutePath)
    }

    private fun refreshDiag() {
        val abi = Build.SUPPORTED_ABIS.firstOrNull() ?: "unknown"
        val err = NanoDeskCore.lastError().ifEmpty { "none" }
        tvDiagSummary.text =
            "Core: ${NanoDeskCore.version()} | ABI: $abi | API: ${Build.VERSION.SDK_INT}\n" +
            "State: ${NanoDeskCore.getState()} | LastError: $err"
        tvDiagLog.text = MainActivity.getLogsText()
    }

    private fun showAccessibilityGuide() {
        val msg = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            getString(R.string.a11y_guide_msg_13)
        } else {
            getString(R.string.a11y_guide_msg_legacy)
        }
        AlertDialog.Builder(this)
            .setTitle(R.string.a11y_guide_title)
            .setMessage(msg)
            .setPositiveButton(R.string.btn_open_a11y) { _, _ ->
                startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
            }
            .setNeutralButton(R.string.btn_app_info) { _, _ ->
                startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
                    data = Uri.fromParts("package", packageName, null)
                })
            }
            .setNegativeButton(R.string.btn_cancel, null)
            .show()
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
