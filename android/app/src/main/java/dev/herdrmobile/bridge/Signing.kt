package dev.herdrmobile.bridge

import java.security.KeyPair
import java.security.MessageDigest
import java.security.Signature
import java.util.Base64

/** Signs requests. The private key never leaves the implementation. */
interface RequestSigner {
    val keyId: String

    /** X.509 SubjectPublicKeyInfo DER, base64: what the bridge stores. */
    val publicKeyBase64: String
    val hardwareBacked: Boolean

    /** ECDSA P-256 over SHA-256, DER encoded. May prompt for biometrics. */
    suspend fun sign(message: ByteArray): ByteArray
}

/** Byte-identical to the Go bridge's and the Swift client's signing string. */
fun signingString(method: String, requestUri: String, ts: Long, nonce: String, body: ByteArray): ByteArray {
    val h = MessageDigest.getInstance("SHA-256").digest(body).joinToString("") { "%02x".format(it) }
    return "herdr-bridge-v1\n$method\n$requestUri\n$ts\n$nonce\n$h".toByteArray()
}

/** JVM-only signer for tests. */
class SoftwareSigner(override val keyId: String, private val pair: KeyPair) : RequestSigner {
    override val publicKeyBase64: String get() = Base64.getEncoder().encodeToString(pair.public.encoded)
    override val hardwareBacked = false

    override suspend fun sign(message: ByteArray): ByteArray =
        Signature.getInstance("SHA256withECDSA").run { initSign(pair.private); update(message); sign() }
}
