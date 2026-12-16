package dev.herdrmobile.bridge

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.HttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.net.URI
import java.net.URLDecoder
import java.util.concurrent.TimeUnit

/** What the computer's `herdr-bridge pair` QR code carries: where the bridge is and a single-use enrollment token. */
data class PairingOffer(val base: HttpUrl, val token: String) {
    val host: String get() = base.host

    companion object {
        private val tokenRe = Regex("^[A-Za-z0-9_-]{16,64}$")

        /** Accepts only `herdrbridge://pair?u=<https url>&t=<token>`; anything else is not ours. */
        fun parse(s: String): PairingOffer? {
            val uri = runCatching { URI(s.trim()) }.getOrNull() ?: return null
            if (uri.scheme != "herdrbridge" || uri.host != "pair") return null
            val q = (uri.rawQuery ?: return null).split("&").mapNotNull {
                val i = it.indexOf('='); if (i < 0) null else it.substring(0, i) to URLDecoder.decode(it.substring(i + 1), "UTF-8")
            }.toMap()
            val t = q["t"] ?: return null
            if (!tokenRe.matches(t)) return null
            val base = runCatching { BridgeClient.checkBase(q["u"] ?: return null) }.getOrNull() ?: return null
            return PairingOffer(base, t)
        }
    }
}

object Pairing {
    /** Sends only the PUBLIC keys. The private keys never leave this phone. */
    suspend fun enroll(offer: PairingOffer, reader: RequestSigner, writer: RequestSigner?,
                       http: OkHttpClient = OkHttpClient.Builder().callTimeout(15, TimeUnit.SECONDS).followRedirects(false).build()) {
        val body = buildJsonObject {
            put("token", offer.token); put("read_id", reader.keyId); put("read_pub", reader.publicKeyBase64)
            if (writer != null) { put("write_id", writer.keyId); put("write_pub", writer.publicKeyBase64) }
        }
        val req = Request.Builder().url(offer.base.newBuilder().addPathSegments("v1/enroll").build())
            .post(body.toString().toRequestBody("application/json".toMediaType())).build()
        withContext(Dispatchers.IO) {
            try {
                http.newCall(req).execute().use { r ->
                    val name = BridgeClient.errorName(r.body?.string().orEmpty())
                    when {
                        r.code == 200 -> Unit
                        r.code == 401 -> throw BridgeException(BridgeException.Kind.PairingRejected, "This code is invalid, expired or already used. Run the pair command on your computer again.")
                        r.code == 409 && name == "already_paired" -> throw BridgeException(BridgeException.Kind.AlreadyPaired,
                            "This computer already has keys named ${reader.keyId}. Remove them there (herdr-bridge devices rm --id ${reader.keyId}) and scan a fresh code.")
                        r.code == 429 -> throw BridgeException(BridgeException.Kind.RateLimited, "Too many requests. Wait a moment.")
                        else -> throw BridgeException(BridgeException.Kind.Server, "Bridge error: " + name.ifEmpty { "HTTP ${r.code}" })
                    }
                }
            } catch (e: IOException) {
                throw BridgeException(BridgeException.Kind.Offline, "Can't reach the bridge. ${e.message ?: ""}")
            }
        }
    }
}
