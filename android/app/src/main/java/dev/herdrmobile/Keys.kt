package dev.herdrmobile

import android.content.Context
import android.os.SystemClock
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyInfo
import android.security.keystore.KeyProperties
import android.security.keystore.StrongBoxUnavailableException
import android.security.keystore.UserNotAuthenticatedException
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.bridge.RequestSigner
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64

/**
 * One biometric/device-credential check that stays valid for a user-chosen window (0 = prompt on every signature).
 * The window lives only in memory: leaving the app ends it. The keystore key is created with the maximum 300 s
 * hardware validity, so the app-level window can only be shorter, never longer.
 */
object AuthWindow {
    const val MAX_TTL = 300
    const val DEFAULT_TTL = 60
    private const val PREF = "writeAuthTTL"

    /** Installed by the activity: shows BiometricPrompt and resumes when the user is verified. */
    @Volatile var prompt: (suspend () -> Unit)? = null
    private val mutex = Mutex()
    private var until = 0L
    private val _unlocked = MutableStateFlow(0L)
    val unlockedUntil: StateFlow<Long> = _unlocked

    fun ttl(ctx: Context) = ctx.prefs.getInt(PREF, DEFAULT_TTL).coerceIn(0, MAX_TTL)
    fun setTtl(ctx: Context, s: Int) { ctx.prefs.edit().putInt(PREF, s.coerceIn(0, MAX_TTL)).apply(); lockNow() }

    fun remainingSeconds(): Int = ((until - SystemClock.elapsedRealtime()) / 1000f).let { if (it > 0) kotlin.math.ceil(it).toInt() else 0 }

    fun lockNow() { until = 0; _unlocked.value = 0 }

    suspend fun ensure(ttlSeconds: Int, force: Boolean = false) = mutex.withLock {
        if (!force && ttlSeconds > 0 && SystemClock.elapsedRealtime() < until) return@withLock
        val p = prompt ?: throw BridgeException(BridgeException.Kind.Cancelled, "Open the app to approve this action.")
        p()
        until = if (ttlSeconds > 0) SystemClock.elapsedRealtime() + ttlSeconds * 1000L else 0
        _unlocked.value = until
    }
}

private val Context.prefs get() = getSharedPreferences("herdr", Context.MODE_PRIVATE)

/** A P-256 key in the Android Keystore (StrongBox / TEE when the phone has it). The private key is not extractable. */
class KeystoreSigner(override val keyId: String, private val alias: String, private val needsAuth: Boolean, private val ctx: Context) : RequestSigner {
    private val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    override val publicKeyBase64: String
        get() = Base64.getEncoder().encodeToString(ks.getCertificate(alias).publicKey.encoded)

    override val hardwareBacked: Boolean
        get() = runCatching {
            val k = ks.getKey(alias, null) as PrivateKey
            KeyFactory.getInstance(k.algorithm, "AndroidKeyStore").getKeySpec(k, KeyInfo::class.java).securityLevel >= KeyProperties.SECURITY_LEVEL_TRUSTED_ENVIRONMENT
        }.getOrDefault(false)

    override suspend fun sign(message: ByteArray): ByteArray {
        val ttl = AuthWindow.ttl(ctx)
        if (needsAuth) AuthWindow.ensure(ttl)
        return try { doSign(message) } catch (e: UserNotAuthenticatedException) {
            AuthWindow.ensure(ttl, force = true)
            doSign(message)
        }
    }

    private fun doSign(message: ByteArray): ByteArray {
        val key = ks.getKey(alias, null) as PrivateKey
        return Signature.getInstance("SHA256withECDSA").run { initSign(key); update(message); sign() }
    }

    companion object {
        fun create(ctx: Context, keyId: String, alias: String, needsAuth: Boolean): KeystoreSigner {
            fun gen(strongBox: Boolean) {
                val b = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
                    .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                    .setDigests(KeyProperties.DIGEST_SHA256)
                if (needsAuth) {
                    b.setUserAuthenticationRequired(true)
                    b.setUserAuthenticationParameters(AuthWindow.MAX_TTL, KeyProperties.AUTH_BIOMETRIC_STRONG or KeyProperties.AUTH_DEVICE_CREDENTIAL)
                    b.setInvalidatedByBiometricEnrollment(true)
                }
                if (strongBox) b.setIsStrongBoxBacked(true)
                KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore").run { initialize(b.build()); generateKeyPair() }
            }
            try { gen(true) } catch (_: StrongBoxUnavailableException) { gen(false) } catch (_: Exception) { gen(false) }
            return KeystoreSigner(keyId, alias, needsAuth, ctx)
        }
    }
}

/**
 * Two independent keys: `<base>-read` (no prompt) and `<base>-write` (biometric / screen lock, reusable for the chosen window).
 * `<base>` is unique per install (e.g. `pixel-8-3f9a`), so any number of phones can pair with one bridge.
 */
class KeyVault(private val ctx: Context) {
    private val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
    val base: String get() = ctx.prefs.getString("keyBase", null) ?: "phone"
    val readId get() = "$base-read"
    val writeId get() = "$base-write"
    private fun alias(id: String) = "herdr.$id"

    fun signer(id: String, create: Boolean): KeystoreSigner? {
        if (ks.containsAlias(alias(id))) return KeystoreSigner(id, alias(id), id == writeId, ctx)
        return if (create) KeystoreSigner.create(ctx, id, alias(id), id == writeId) else null
    }

    fun hasKeys() = ks.containsAlias(alias(readId))

    /** Picks a fresh identity the bridge has never seen. Call before creating keys for a new pairing. */
    fun newIdentity(deviceName: String) {
        val slug = deviceName.lowercase().map { if (it.isLetterOrDigit() && it.code < 128) it else '-' }.joinToString("").take(18)
            .split("-").filter { it.isNotEmpty() }.joinToString("-").ifEmpty { "phone" }
        ctx.prefs.edit().putString("keyBase", "$slug-%04x".format((0..0xffff).random())).apply()
    }

    fun forget() {
        listOf(readId, writeId).forEach { runCatching { ks.deleteEntry(alias(it)) } }
        ctx.prefs.edit().remove("keyBase").apply()
        AuthWindow.lockNow()
    }
}
