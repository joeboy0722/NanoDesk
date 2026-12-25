package com.nanodesk.android

import android.inputmethodservice.InputMethodService
import android.view.KeyEvent
import android.view.View
import android.view.inputmethod.EditorInfo

/**
 * 輕量原生 InputMethodService：僅於使用者選擇啟用 NanoDesk 遠端輸入法時，
 * 透過 InputConnection 直接對 YouTube、瀏覽器、WebView 等第三方 App 提交文字與按鍵，
 * 解決 AccessibilityNodeInfo ACTION_SET_TEXT 在部分自訂輸入框受限的問題。
 */
class NanoDeskInputMethodService : InputMethodService() {

    companion object {
        @Volatile
        private var instance: NanoDeskInputMethodService? = null

        val isActive: Boolean
            get() = instance != null

        fun commitText(text: String): Boolean {
            val svc = instance ?: return false
            val ic = svc.currentInputConnection ?: return false
            return ic.commitText(text, 1)
        }

        fun deleteBackspace(): Boolean {
            val svc = instance ?: return false
            val ic = svc.currentInputConnection ?: return false
            val sel = ic.getSelectedText(0)
            return if (!sel.isNullOrEmpty()) {
                ic.commitText("", 1)
            } else {
                ic.deleteSurroundingText(1, 0)
            }
        }

        fun sendEnter(): Boolean {
            val svc = instance ?: return false
            val ic = svc.currentInputConnection ?: return false
            ic.sendKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_ENTER))
            ic.sendKeyEvent(KeyEvent(KeyEvent.ACTION_UP, KeyEvent.KEYCODE_ENTER))
            return true
        }

        fun pasteFromClipboard(): Boolean {
            val svc = instance ?: return false
            val ic = svc.currentInputConnection ?: return false
            return ic.performContextMenuAction(android.R.id.paste)
        }
    }

    override fun onCreate() {
        super.onCreate()
        instance = this
    }

    override fun onDestroy() {
        if (instance === this) instance = null
        super.onDestroy()
    }

    override fun onCreateInputView(): View {
        return View(this).apply { visibility = View.GONE }
    }

    override fun onEvaluateInputViewShown(): Boolean = false

    override fun onStartInput(attribute: EditorInfo?, restarting: Boolean) {
        super.onStartInput(attribute, restarting)
        instance = this
    }
}
