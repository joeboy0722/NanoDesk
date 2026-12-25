package com.nanodesk.android

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * 使用 AndroidKeyStore AES-256-GCM 保護裝置身分私鑰（Ed25519）、伺服器與角色密碼設定、
 * 以及最近連線歷史（SavedComputer），不引入第三方加密套件。
 */
object SecureStore {
    private const val KEYSTORE_PROVIDER = "AndroidKeyStore"
    private const val KEY_ALIAS = "nanodesk_identity_aes_v1"
    private const val TRANSFORMATION = "AES/GCM/NoPadding"
    private const val GCM_TAG_BITS = 128
    private const val IDENTITY_FILE = "identity.enc"
    private const val SETTINGS_FILE = "settings.enc"
    private const val HISTORY_FILE = "history.enc"

    data class AppSettings(
        val serverUrl: String = "",
        val caPem: String = "",
        val accessKey: String = "",
        val viewPassword: String = "",
        val standardPassword: String = "",
        val adminPassword: String = "",
        val themeMode: Int = 0, // 0=跟隨系統, 1=淺色, 2=深色
        val defaultTrackpad: Boolean = false
    )

    data class SavedComputer(
        val server: String,
        val id: String,
        val name: String = "",
        val password: String = "",
        val lastConnected: Long = 0L
    )

    private fun getOrCreateKey(): SecretKey {
        val ks = KeyStore.getInstance(KEYSTORE_PROVIDER).apply { load(null) }
        val existing = ks.getEntry(KEY_ALIAS, null) as? KeyStore.SecretKeyEntry
        if (existing != null) return existing.secretKey

        val spec = KeyGenParameterSpec.Builder(
            KEY_ALIAS,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()

        val kg = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE_PROVIDER)
        kg.init(spec)
        return kg.generateKey()
    }

    private fun encrypt(plain: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
        val iv = cipher.iv
        val enc = cipher.doFinal(plain)
        return ByteArray(1 + iv.size + enc.size).apply {
            this[0] = iv.size.toByte()
            System.arraycopy(iv, 0, this, 1, iv.size)
            System.arraycopy(enc, 0, this, 1 + iv.size, enc.size)
        }
    }

    private fun decrypt(blob: ByteArray): ByteArray {
        if (blob.size < 2) error("invalid encrypted blob")
        val ivLen = blob[0].toInt() and 0xFF
        if (blob.size < 1 + ivLen + 16) error("truncated encrypted blob")
        val iv = blob.copyOfRange(1, 1 + ivLen)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(), GCMParameterSpec(GCM_TAG_BITS, iv))
        return cipher.doFinal(blob, 1 + ivLen, blob.size - 1 - ivLen)
    }

    fun loadPrivateKey(context: Context): ByteArray? {
        val f = File(context.filesDir, IDENTITY_FILE)
        if (!f.exists()) return null
        return runCatching { decrypt(f.readBytes()) }.getOrNull()
    }

    fun savePrivateKey(context: Context, key: ByteArray) {
        File(context.filesDir, IDENTITY_FILE).writeBytes(encrypt(key))
    }

    fun loadSettings(context: Context): AppSettings {
        val f = File(context.filesDir, SETTINGS_FILE)
        if (!f.exists()) return AppSettings()
        return runCatching {
            val json = JSONObject(String(decrypt(f.readBytes()), Charsets.UTF_8))
            AppSettings(
                serverUrl = json.optString("server_url", ""),
                caPem = json.optString("ca_pem", ""),
                accessKey = json.optString("access_key", ""),
                viewPassword = json.optString("view_password", ""),
                standardPassword = json.optString("standard_password", ""),
                adminPassword = json.optString("admin_password", ""),
                themeMode = json.optInt("theme_mode", 0),
                defaultTrackpad = json.optBoolean("default_trackpad", false)
            )
        }.getOrDefault(AppSettings())
    }

    fun saveSettings(context: Context, settings: AppSettings) {
        val json = JSONObject().apply {
            put("server_url", settings.serverUrl)
            put("ca_pem", settings.caPem)
            put("access_key", settings.accessKey)
            put("view_password", settings.viewPassword)
            put("standard_password", settings.standardPassword)
            put("admin_password", settings.adminPassword)
            put("theme_mode", settings.themeMode)
            put("default_trackpad", settings.defaultTrackpad)
        }
        File(context.filesDir, SETTINGS_FILE).writeBytes(
            encrypt(json.toString().toByteArray(Charsets.UTF_8))
        )
    }

    private fun loadAllHistory(context: Context): MutableList<SavedComputer> {
        val f = File(context.filesDir, HISTORY_FILE)
        if (!f.exists()) return mutableListOf()
        return runCatching {
            val arr = JSONArray(String(decrypt(f.readBytes()), Charsets.UTF_8))
            val out = mutableListOf<SavedComputer>()
            for (i in 0 until arr.length()) {
                val o = arr.getJSONObject(i)
                out.add(
                    SavedComputer(
                        server = o.optString("server", ""),
                        id = o.optString("id", ""),
                        name = o.optString("name", ""),
                        password = o.optString("password", ""),
                        lastConnected = o.optLong("last_connected", 0L)
                    )
                )
            }
            out
        }.getOrDefault(mutableListOf())
    }

    private fun persistAllHistory(context: Context, items: List<SavedComputer>) {
        val arr = JSONArray()
        for (c in items.take(40)) {
            arr.put(JSONObject().apply {
                put("server", c.server)
                put("id", c.id)
                put("name", c.name)
                put("password", c.password)
                put("last_connected", c.lastConnected)
            })
        }
        File(context.filesDir, HISTORY_FILE).writeBytes(
            encrypt(arr.toString().toByteArray(Charsets.UTF_8))
        )
    }

    fun loadHistory(context: Context, server: String): List<SavedComputer> {
        return loadAllHistory(context)
            .filter { it.server == server && it.id.length == 10 }
            .sortedByDescending { it.lastConnected }
    }

    fun saveComputer(context: Context, entry: SavedComputer) {
        if (entry.server.isEmpty() || entry.id.length != 10) return
        val all = loadAllHistory(context)
        val idx = all.indexOfFirst { it.server == entry.server && it.id == entry.id }
        val merged = if (idx >= 0) {
            val prev = all[idx]
            all.removeAt(idx)
            entry.copy(
                name = entry.name.ifEmpty { prev.name },
                password = if (entry.password.isEmpty() && entry.lastConnected > prev.lastConnected) prev.password else entry.password
            )
        } else {
            entry
        }
        all.add(0, merged)
        persistAllHistory(context, all)
    }

    fun updateComputer(context: Context, server: String, id: String, name: String, password: String) {
        val all = loadAllHistory(context)
        val idx = all.indexOfFirst { it.server == server && it.id == id }
        if (idx >= 0) {
            all[idx] = all[idx].copy(name = name.trim(), password = password)
        } else {
            all.add(0, SavedComputer(server = server, id = id, name = name.trim(), password = password, lastConnected = System.currentTimeMillis()))
        }
        persistAllHistory(context, all)
    }

    fun removeComputer(context: Context, server: String, id: String) {
        val all = loadAllHistory(context)
        all.removeAll { it.server == server && it.id == id }
        persistAllHistory(context, all)
    }
}
