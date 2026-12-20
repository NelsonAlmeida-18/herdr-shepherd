package dev.herdrmobile.bridge

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.withContext
import kotlinx.serialization.DeserializationStrategy
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.serializer
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.util.Base64
import java.util.UUID
import java.util.concurrent.TimeUnit

class BridgeClient(
    val base: HttpUrl,
    private val reader: RequestSigner,
    private val writer: RequestSigner?,
    private val http: OkHttpClient = defaultHttp(),
    private val clock: () -> Long = { System.currentTimeMillis() / 1000 },
) {
    val canWrite get() = writer != null
    private val slowHttp = http.newBuilder().readTimeout(60, TimeUnit.SECONDS).callTimeout(75, TimeUnit.SECONDS).build()

    suspend fun agents() = get<AgentList>("v1", "agents").agents
    suspend fun terminals() = get<TerminalList>("v1", "terminals").terminals
    suspend fun screen(pane: String, lines: Int = 200, terminal: Boolean = false) =
        get<Screen>("v1", if (terminal) "terminals" else "agents", pane, "screen", query = listOf("lines" to lines.toString()))

    suspend fun transcript(pane: String, limit: Int = 60) =
        get<Transcript>("v1", "agents", pane, "transcript", query = listOf("limit" to limit.toString()))

    suspend fun changes(pane: String) = get<Changes>("v1", "agents", pane, "changes")
    suspend fun file(pane: String, path: String) = get<FileContent>("v1", "agents", pane, "file", query = listOf("path" to path))

    suspend fun merge(pane: String) = get<MergeStatus>("v1", "agents", pane, "merge").pr
    suspend fun turns(pane: String) = get<TurnList>("v1", "agents", pane, "turns").turns
    suspend fun turn(pane: String, n: Int) = get<TurnDiff>("v1", "agents", pane, "turns", n.toString())
    suspend fun autoApprove(pane: String) = get<AutoApproveStatus>("v1", "agents", pane, "autoapprove")
    suspend fun battery() = get<SettingsReply>("v1", "settings").battery
    suspend fun bluetoothLid() = get<SettingsReply>("v1", "settings").bluetoothLid
    suspend fun setBluetoothLid(on: Boolean) =
        decode<SettingsReply>(write("POST", buildJsonObject { put("bluetooth_lid", on) }.toString().toByteArray(), "v1", "settings"), serializer()).bluetoothLid
    suspend fun notes(pane: String) = get<NotesReply>("v1", "agents", pane, "notes").notes
    suspend fun addNote(pane: String, text: String) = editNotes(pane, "text", text)
    suspend fun deleteNote(pane: String, id: String) = editNotes(pane, "delete", id)
    private suspend fun editNotes(pane: String, key: String, value: String) =
        decode<NotesReply>(write("POST", buildJsonObject { put(key, value) }.toString().toByteArray(), "v1", "agents", pane, "notes"), serializer()).notes
    suspend fun dispatchTemplates() = get<DispatchTemplates>("v1", "dispatch", "templates")

    suspend fun setViewed(pane: String, paths: List<String>, viewed: Boolean) {
        post(buildJsonObject { putJsonArray("paths") { paths.forEach { add(JsonPrimitive(it)) } }; put("viewed", viewed) }, "v1", "agents", pane, "viewed")
    }

    /** 0 minutes cancels. */
    suspend fun setAutoApprove(pane: String, minutes: Int) =
        decode<AutoApproveStatus>(write("POST", buildJsonObject { put("minutes", minutes) }.toString().toByteArray(), "v1", "agents", pane, "autoapprove"), serializer())

    /** The body is the raw image; the signature covers its hash like any other body. */
    suspend fun upload(pane: String, image: ByteArray) =
        decode<UploadResult>(write("POST", image, "v1", "agents", pane, "upload", contentType = "image/jpeg", client = slowHttp), serializer())

    /** Creating the worktree and starting the agent can take ~40 s. */
    suspend fun dispatch(template: String, prompt: String) =
        decode<DispatchResult>(write("POST", buildJsonObject { put("template", template); put("prompt", prompt) }.toString().toByteArray(), "v1", "dispatch", client = slowHttp), serializer())

    /** `revision` binds the action to the screen the user actually looked at. */
    suspend fun sendKeys(keys: List<String>, pane: String, revision: Long) {
        post(buildJsonObject { putJsonArray("keys") { keys.forEach { add(JsonPrimitive(it)) } }; put("revision", revision) }, "v1", "agents", pane, "keys")
    }

    suspend fun prompt(text: String, pane: String, revision: Long) {
        post(buildJsonObject { put("text", text); put("revision", revision) }, "v1", "agents", pane, "prompt")
    }

    suspend fun devices() = get<DeviceList>("v1", "devices").devices
    suspend fun audit(limit: Int = 50) = get<AuditList>("v1", "audit", query = listOf("limit" to limit.toString())).entries

    /** Removes the device and its read/write sibling. */
    suspend fun revoke(id: String) = write("DELETE", ByteArray(0), "v1", "devices", id)

    /** Revokes every device. Re-pairing needs the computer. */
    suspend fun panic() = write("POST", """{"confirm":"panic"}""".toByteArray(), "v1", "panic")

    /** One item per SSE `data:` line; the first emission is the connection opening. */
    fun events(): Flow<Boolean> = callbackFlow {
        val req = build("GET", listOf("v1", "events"), emptyList(), ByteArray(0), reader)
        val call = http.newBuilder().readTimeout(45, TimeUnit.SECONDS).build().newCall(req)
        try {
            val resp = call.execute()
            resp.use {
                if (it.code != 200) throw BridgeException.map(it.code, "")
                trySend(true)
                val src = it.body!!.source()
                while (true) {
                    val line = src.readUtf8Line() ?: break
                    if (line.startsWith("data:")) trySend(false)
                }
            }
            close()
        } catch (e: IOException) {
            close(BridgeException(BridgeException.Kind.Offline, "Can't reach the bridge. ${e.message ?: ""}"))
        } catch (e: Throwable) { close(e) }
        awaitClose { call.cancel() }
    }.flowOn(Dispatchers.IO)

    internal suspend fun build(method: String, segments: List<String>, query: List<Pair<String, String>>, body: ByteArray, signer: RequestSigner,
                               nonce: String = UUID.randomUUID().toString().replace("-", ""), contentType: String = "application/json"): Request {
        val url = base.newBuilder().apply {
            segments.forEach { addPathSegment(it) }
            query.forEach { (k, v) -> addQueryParameter(k, v) }
        }.build()
        val uri = url.encodedPath + (url.encodedQuery?.let { "?$it" } ?: "")
        val ts = clock()
        val sig = signer.sign(signingString(method, uri, ts, nonce, body))
        return Request.Builder().url(url)
            .method(method, if (method == "GET") null else body.toRequestBody(contentType.toMediaType()))
            .header("X-Key-Id", signer.keyId).header("X-Ts", ts.toString()).header("X-Nonce", nonce)
            .header("X-Sig", Base64.getEncoder().encodeToString(sig))
            .build()
    }

    private suspend inline fun <reified T> get(vararg path: String, query: List<Pair<String, String>> = emptyList()): T =
        decode(send(build("GET", path.toList(), query, ByteArray(0), reader)), serializer())

    private suspend fun post(body: JsonObject, vararg path: String) = write("POST", body.toString().toByteArray(), *path)

    private suspend fun write(method: String, body: ByteArray, vararg path: String, contentType: String = "application/json", client: OkHttpClient = http): String {
        val w = writer ?: throw BridgeException(BridgeException.Kind.Forbidden, "This device has read-only access.")
        return send(build(method, path.toList(), emptyList(), body, w, contentType = contentType), client)
    }

    private suspend fun send(req: Request, client: OkHttpClient = http): String = withContext(Dispatchers.IO) {
        try {
            client.newCall(req).execute().use { r ->
                val text = r.body?.string().orEmpty()
                if (r.code != 200) throw BridgeException.map(r.code, errorName(text))
                text
            }
        } catch (e: IOException) {
            throw BridgeException(BridgeException.Kind.Offline, "Can't reach the bridge. ${e.message ?: ""}")
        }
    }

    private fun <T> decode(text: String, s: DeserializationStrategy<T>): T = BridgeJson.decodeFromString(s, text)

    companion object {
        fun defaultHttp(): OkHttpClient = OkHttpClient.Builder()
            .connectTimeout(10, TimeUnit.SECONDS).readTimeout(20, TimeUnit.SECONDS).callTimeout(30, TimeUnit.SECONDS)
            .followRedirects(false).followSslRedirects(false).build()

        /** https only (or loopback for local testing), no path prefix. */
        fun checkBase(s: String): HttpUrl {
            val u = s.trim().toHttpUrlOrNull() ?: throw BridgeException(BridgeException.Kind.InsecureUrl, "Use an https:// address (Tailscale Serve) or localhost.")
            val loopback = u.host in setOf("localhost", "127.0.0.1", "::1", "[::1]")
            if ((u.scheme != "https" && !(u.scheme == "http" && loopback)) || u.encodedPath != "/") {
                throw BridgeException(BridgeException.Kind.InsecureUrl, "Use an https:// address (Tailscale Serve) or localhost.")
            }
            return u
        }

        internal fun errorName(text: String): String =
            runCatching { (BridgeJson.parseToJsonElement(text) as? JsonObject)?.get("error")?.let { (it as? JsonPrimitive)?.content } }.getOrNull().orEmpty()
    }
}
