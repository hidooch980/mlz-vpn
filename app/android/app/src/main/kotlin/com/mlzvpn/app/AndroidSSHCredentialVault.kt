package com.mlzvpn.app

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import org.json.JSONObject
import java.io.File
import java.security.KeyStore
import java.security.MessageDigest
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Encrypted SSH credential storage.
 *
 * The AES key is non-exportable and held by Android Keystore. Credential
 * ciphertext is stored in app-private files; node IDs are authenticated as
 * GCM AAD and hashed before being used as filenames. No plaintext credential
 * is written to SharedPreferences, logs, or external storage.
 *
 * Credential entry is provided by a native Android dialog in MainActivity.
 * Secret material is not sent through Flutter/Dart MethodChannel arguments;
 * the native dialog calls put() directly. JVM/Kotlin Strings and JSON
 * intermediates cannot be reliably zeroized, so in-memory clearing is best effort.
 */
internal class AndroidSSHCredentialVault(context: Context) {
    private val appContext = context.applicationContext
    private val directory = File(appContext.filesDir, "secure-ssh").apply {
        if (!exists() && !mkdirs()) throw IllegalStateException("secure credential directory unavailable")
    }

    fun put(nodeId: String, password: String = "", privateKey: ByteArray? = null) {
        synchronized(PROCESS_LOCK) {
        validateNodeId(nodeId)
        require((password.isNotEmpty()) xor (privateKey != null && privateKey.isNotEmpty())) {
            "exactly one SSH password or private key is required"
        }
        val payload = JSONObject()
            .put("password", password)
            .put("private_key_base64", privateKey?.let {
                android.util.Base64.encodeToString(it, android.util.Base64.NO_WRAP)
            } ?: "")
            .toString()
            .toByteArray(Charsets.UTF_8)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
        cipher.updateAAD(nodeId.toByteArray(Charsets.UTF_8))
        val encrypted = cipher.doFinal(payload)
        val envelope = JSONObject()
            .put("version", 1)
            .put("iv", android.util.Base64.encodeToString(cipher.iv, android.util.Base64.NO_WRAP))
            .put("ciphertext", android.util.Base64.encodeToString(encrypted, android.util.Base64.NO_WRAP))
            .toString()
            .toByteArray(Charsets.UTF_8)
        val target = AtomicFile(fileFor(nodeId))
        var stream: java.io.FileOutputStream? = null
        try {
            stream = target.startWrite()
            stream.write(envelope)
            stream.fd.sync()
            target.finishWrite(stream)
        } catch (e: Exception) {
            if (stream != null) target.failWrite(stream)
            throw e
        } finally {
            payload.fill(0)
            encrypted.fill(0)
            envelope.fill(0)
        }
            }
    }

    fun resolve(nodeId: String): String {
        synchronized(PROCESS_LOCK) {
        validateNodeId(nodeId)
        val file = fileFor(nodeId)
        if (!file.isFile) return ""
        val envelopeText = AtomicFile(file).openRead().bufferedReader(Charsets.UTF_8).use { it.readText() }
        val envelope = JSONObject(envelopeText)
        require(envelope.optInt("version", -1) == 1) { "unsupported SSH credential format" }
        val iv = android.util.Base64.decode(envelope.getString("iv"), android.util.Base64.NO_WRAP)
        val ciphertext = android.util.Base64.decode(envelope.getString("ciphertext"), android.util.Base64.NO_WRAP)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(), GCMParameterSpec(128, iv))
        cipher.updateAAD(nodeId.toByteArray(Charsets.UTF_8))
        val plaintext = cipher.doFinal(ciphertext)
        return try {
            String(plaintext, Charsets.UTF_8)
        } finally {
            plaintext.fill(0)
            ciphertext.fill(0)
            iv.fill(0)
        }
            }
    }

    fun delete(nodeId: String): Boolean {
        synchronized(PROCESS_LOCK) {
        validateNodeId(nodeId)
        val target = AtomicFile(fileFor(nodeId))
        val file = fileFor(nodeId)
        if (!file.exists()) return true
        target.delete()
        return !file.exists()
            }
    }

    fun contains(nodeId: String): Boolean {
        synchronized(PROCESS_LOCK) {
        validateNodeId(nodeId)
        return fileFor(nodeId).isFile
            }
    }

    private fun getOrCreateKey(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val alias = KEY_ALIAS
        (store.getKey(alias, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        generator.init(
            KeyGenParameterSpec.Builder(
                alias,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setRandomizedEncryptionRequired(true)
                .setKeySize(256)
                .build()
        )
        return generator.generateKey()
    }

    private fun fileFor(nodeId: String): File {
        val digest = MessageDigest.getInstance("SHA-256")
            .digest(nodeId.toByteArray(Charsets.UTF_8))
        val name = digest.joinToString("") { "%02x".format(it) } + ".cred"
        digest.fill(0)
        return File(directory, name)
    }

    private fun validateNodeId(nodeId: String) {
        require(nodeId.isNotBlank() && nodeId.length <= 256 && nodeId.none { it.isISOControl() }) {
            "invalid SSH credential identifier"
        }
    }

    companion object {
        private val PROCESS_LOCK = Any()
        private const val KEY_ALIAS = "mlz-vpn-ssh-credentials-v1"
    }
}
