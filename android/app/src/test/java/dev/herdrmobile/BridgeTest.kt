package dev.herdrmobile

import dev.herdrmobile.bridge.BridgeClient
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.bridge.BridgeJson
import dev.herdrmobile.bridge.DeviceList
import dev.herdrmobile.bridge.DiffKind
import dev.herdrmobile.bridge.Screen
import dev.herdrmobile.bridge.PairingOffer
import dev.herdrmobile.bridge.RequestSigner
import dev.herdrmobile.bridge.SoftwareSigner
import dev.herdrmobile.bridge.parseDiff
import dev.herdrmobile.bridge.signingString
import dev.herdrmobile.bridge.tail
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.File
import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64

class BridgeTest {
    private fun signer(id: String): SoftwareSigner {
        val kp = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
        return SoftwareSigner(id, kp)
    }

    private fun verify(s: RequestSigner, msg: ByteArray, sig: ByteArray): Boolean {
        val pub = java.security.KeyFactory.getInstance("EC").generatePublic(java.security.spec.X509EncodedKeySpec(Base64.getDecoder().decode(s.publicKeyBase64)))
        return Signature.getInstance("SHA256withECDSA").run { initVerify(pub); update(msg); verify(sig) }
    }

    /** Same request the Swift test builds; also writes the fixture the Go bridge verifies (FIXTURE_OUT=...). */
    @Test fun signedRequestMatchesWireAndEmitsFixture(): Unit = runBlocking {
        val w = signer("pixel-3f9a-write")
        val c = BridgeClient(BridgeClient.checkBase("https://mac.tailnet.ts.net"), w, w, clock = { 1_800_000_000 })
        val body = """{"keys":["y"],"revision":7}""".toByteArray()
        val nonce = "0123456789abcdef0123456789abcdef"
        val req = c.build("POST", listOf("v1", "agents", "w1:p1", "keys"), listOf("a" to "b c"), body, w, nonce)
        val uri = req.url.encodedPath + "?" + req.url.encodedQuery
        assertEquals("/v1/agents/w1:p1/keys?a=b%20c", uri)
        val sig = Base64.getDecoder().decode(req.header("X-Sig"))
        assertTrue(verify(w, signingString("POST", uri, 1_800_000_000, nonce, body), sig))
        assertFalse(verify(w, signingString("POST", uri, 1_800_000_000, nonce, body + 1), sig))
        assertEquals("pixel-3f9a-write", req.header("X-Key-Id"))
        System.getenv("FIXTURE_OUT")?.let {
            File(it).writeText(
                """{"pub":"${w.publicKeyBase64}","id":"${w.keyId}","method":"POST","uri":"$uri","ts":1800000000,"nonce":"$nonce","body":${"\"" + String(body).replace("\"", "\\\"") + "\""},"sig":"${Base64.getEncoder().encodeToString(sig)}"}""",
            )
        }
    }

    @Test fun pairingOfferParsing() {
        val t = "0123456789abcdefghijkl"
        val ok = "herdrbridge://pair?u=https%3A%2F%2Fmac.tailnet.ts.net&t=$t"
        assertEquals("mac.tailnet.ts.net", PairingOffer.parse(ok)?.host)
        assertEquals(t, PairingOffer.parse(ok)?.token)
        assertNotNull(PairingOffer.parse("  $ok\n"))
        for (bad in listOf(
            "https://mac.tailnet.ts.net", "herdrbridge://other?u=https%3A%2F%2Fx.ts.net&t=$t",
            "herdrbridge://pair?u=http%3A%2F%2Fevil.example&t=$t", "herdrbridge://pair?u=https%3A%2F%2Fx.ts.net%2Fp&t=$t",
            "herdrbridge://pair?u=https%3A%2F%2Fx.ts.net&t=short", "herdrbridge://pair?u=https%3A%2F%2Fx.ts.net&t=$t%0A%0A%0A", "herdrbridge://pair?t=$t",
        )) assertNull(bad, PairingOffer.parse(bad))
        assertNotNull(PairingOffer.parse("herdrbridge://pair?u=http%3A%2F%2F127.0.0.1%3A7777&t=$t"))
    }

    @Test fun refusesPlainHttpAndPaths() {
        for (bad in listOf("http://mac.local", "ftp://x", "https://x.ts.net/prefix", "not a url")) {
            try { BridgeClient.checkBase(bad); fail(bad) } catch (e: BridgeException) { assertEquals(BridgeException.Kind.InsecureUrl, e.kind) }
        }
    }

    @Test fun parsesUnifiedDiff() {
        val d = parseDiff("diff --git a/x.txt b/x.txt\nindex 1..2 100644\n--- a/x.txt\n+++ b/x.txt\n@@ -1,2 +1,2 @@\n ctx\n-old\n+new\n")
        assertEquals(1, d.size)
        assertEquals("x.txt", d[0].path)
        assertEquals(1, d[0].additions); assertEquals(1, d[0].deletions)
        assertEquals(DiffKind.Hunk, d[0].lines.first { it.text.startsWith("@@") }.kind)
        // "--- a/x.txt" and "+++ b/x.txt" before the hunk are metadata, not changes.
        assertEquals(2, d[0].lines.count { it.kind == DiffKind.Meta && (it.text.startsWith("---") || it.text.startsWith("+++")) })
    }

    @Test fun tailKeepsLastNonEmptyLines() = assertEquals("b\nc", "a\n\n b \n\nc\n".tail(2))

    @Test fun clientEndToEnd(): Unit = runBlocking {
        MockWebServer().use { srv ->
            srv.enqueue(MockResponse().setBody("""{"agents":[{"pane_id":"p1","agent":"claude","agent_status":"blocked","cwd":"/Users/me/proj"}]}"""))
            srv.enqueue(MockResponse().setBody("""{"pane_id":"p1","text":"Run it? (y/n)","truncated":false,"revision":42}"""))
            srv.enqueue(MockResponse().setBody("""{"status":"ok"}"""))
            srv.enqueue(MockResponse().setResponseCode(409).setBody("""{"error":"stale_screen"}"""))
            srv.start()
            val r = signer("p-read"); val w = signer("p-write")
            val c = BridgeClient(srv.url("/"), r, w)
            val a = c.agents().single()
            assertEquals("proj", a.folder); assertEquals("Needs you", a.status.label)
            val s = c.screen("p1")
            assertEquals(42L, s.revision)
            c.sendKeys(listOf("y"), "p1", s.revision)
            try { c.prompt("hi", "p1", 41); fail() } catch (e: BridgeException) { assertEquals(BridgeException.Kind.StaleScreen, e.kind) }

            val read = srv.takeRequest(); val shot = srv.takeRequest(); val keys = srv.takeRequest()
            assertEquals("p-read", read.getHeader("X-Key-Id")); assertEquals("p-read", shot.getHeader("X-Key-Id"))
            assertEquals("p-write", keys.getHeader("X-Key-Id")) // writes use the write key only
            assertEquals("""{"keys":["y"],"revision":42}""", keys.body.readUtf8())
            val uri = shot.path!!
            assertTrue(verify(r, signingString("GET", uri, shot.getHeader("X-Ts")!!.toLong(), shot.getHeader("X-Nonce")!!, ByteArray(0)), Base64.getDecoder().decode(shot.getHeader("X-Sig"))))
        }
    }

    @Test fun readOnlyClientCannotWrite(): Unit = runBlocking {
        val c = BridgeClient(BridgeClient.checkBase("https://x.ts.net"), signer("r"), null)
        try { c.sendKeys(listOf("y"), "p", 1); fail() } catch (e: BridgeException) { assertEquals(BridgeException.Kind.Forbidden, e.kind) }
    }

    @Test fun decodesPromptAndAdminPayloads() {
        val sc = BridgeJson.decodeFromString<Screen>("""{"pane_id":"p","text":"t","revision":3,"prompt":{"question":"Do you want to proceed?","options":[{"key":"1","label":"Yes"},{"key":"3","label":"No"}]}}""")
        assertEquals(listOf("1", "3"), sc.prompt!!.options.map { it.key })
        assertNull(BridgeJson.decodeFromString<Screen>("""{"pane_id":"p","text":"t","revision":3}""").prompt)
        val d = BridgeJson.decodeFromString<DeviceList>("""{"devices":[{"id":"pixel-1a2b-write","scope":"write","self":true}]}""").devices.single()
        assertEquals("pixel-1a2b", d.name)
    }

    @Test fun adminCallsAreSignedWithTheWriteKey(): Unit = runBlocking {
        MockWebServer().use { srv ->
            srv.enqueue(MockResponse().setBody("""{"revoked":["x"]}"""))
            srv.enqueue(MockResponse().setBody("""{"status":"ok"}"""))
            val c = BridgeClient(BridgeClient.checkBase(srv.url("/").toString()), signer("p-read"), signer("p-write"))
            c.revoke("pixel-1a2b-read"); c.panic()
            val rev = srv.takeRequest(); val pan = srv.takeRequest()
            assertEquals("DELETE", rev.method); assertEquals("/v1/devices/pixel-1a2b-read", rev.path); assertEquals("p-write", rev.getHeader("X-Key-Id"))
            assertEquals("POST /v1/panic", pan.method + " " + pan.path); assertEquals("""{"confirm":"panic"}""", pan.body.readUtf8())
        }
    }
}
