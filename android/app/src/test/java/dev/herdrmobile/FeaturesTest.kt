package dev.herdrmobile

import dev.herdrmobile.bridge.AutoApproveStatus
import dev.herdrmobile.bridge.Changes
import dev.herdrmobile.bridge.BridgeClient
import dev.herdrmobile.bridge.BridgeException
import dev.herdrmobile.bridge.BluetoothLid
import dev.herdrmobile.bridge.BridgeJson
import dev.herdrmobile.bridge.SettingsReply
import dev.herdrmobile.bridge.Agent
import dev.herdrmobile.bridge.DispatchTemplates
import dev.herdrmobile.bridge.Inbox
import dev.herdrmobile.bridge.MergeStatus
import dev.herdrmobile.bridge.NotesReply
import dev.herdrmobile.bridge.Readiness
import dev.herdrmobile.bridge.SoftwareSigner
import dev.herdrmobile.bridge.TurnList
import dev.herdrmobile.bridge.checksText
import dev.herdrmobile.bridge.clockTime
import dev.herdrmobile.bridge.fitWithin
import dev.herdrmobile.bridge.readiness
import dev.herdrmobile.bridge.sampleSize
import dev.herdrmobile.bridge.signingString
import dev.herdrmobile.bridge.threadsText
import dev.herdrmobile.bridge.withImageRef
import kotlinx.coroutines.runBlocking
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.security.KeyPairGenerator
import java.security.spec.ECGenParameterSpec
import java.time.ZoneOffset
import java.util.Base64

class FeaturesTest {
    private fun signer(id: String) =
        SoftwareSigner(id, KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair())

    @Test fun mergeWithoutPullRequest() = assertNull(BridgeJson.decodeFromString<MergeStatus>("""{"pr":null}""").pr)

    @Test fun mergeReadinessNeverReadyWhenUnknown() {
        val pr = BridgeJson.decodeFromString<MergeStatus>(
            """{"pr":{"number":7,"title":"Add x","url":"https://github.com/o/r/pull/7","state":"OPEN","draft":false,
            "checks":[{"name":"ci","state":"pass"}],"check_counts":{"pass":3,"fail":1,"pending":2},
            "unresolved_threads":-1,"open_todos":0,"blockers":[],"ready":false}}""",
        ).pr!!
        assertEquals(Readiness.Unknown, pr.readiness)
        assertEquals("unknown", pr.threadsText)
        assertEquals("3 passing · 1 failing · 2 pending", pr.checksText)
        // Even a (buggy) ready=true must not read as ready while threads are unknown.
        assertEquals(Readiness.Unknown, pr.copy(ready = true).readiness)
        assertEquals(Readiness.Blocked, pr.copy(blockers = listOf("Still a draft")).readiness)
        assertEquals(Readiness.Ready, pr.copy(ready = true, unresolvedThreads = 0).readiness)
    }

    @Test fun checkTotalsFallBackToCheckList() {
        val pr = BridgeJson.decodeFromString<MergeStatus>("""{"pr":{"number":1,"checks":[{"name":"a","state":"pass"},{"name":"b","state":"fail"}]}}""").pr!!
        assertEquals("1 passing · 1 failing · 0 pending", pr.checksText)
    }

    @Test fun parsesTurnsTemplatesAutoApproveAndViewed() {
        val t = BridgeJson.decodeFromString<TurnList>("""{"turns":[{"n":2,"started":"2026-01-02T15:04:05Z","ended":"0001-01-01T00:00:00Z","files":3,"running":true},{"n":1,"started":"x","files":0,"running":false}],"running":true}""").turns
        assertEquals(listOf(2, 1), t.map { it.n }); assertTrue(t[0].running); assertEquals(3, t[0].files)
        val d = BridgeJson.decodeFromString<DispatchTemplates>("""{"available":true,"templates":[{"name":"fix","agent":"claude","repo":"proj"}]}""")
        assertTrue(d.available); assertEquals("proj", d.templates.single().repo)
        val a = BridgeJson.decodeFromString<AutoApproveStatus>("""{"available":true,"enabled":true,"until":"2026-01-02T15:04:05.123456+01:00","approved":2}""")
        assertTrue(a.enabled); assertEquals(2, a.approved)
        assertFalse(BridgeJson.decodeFromString<AutoApproveStatus>("""{"available":false,"enabled":false}""").available)
        val c = BridgeJson.decodeFromString<Changes>("""{"root":"/r","branch":"b","diff":"","files":[{"path":"a","status":"M","viewed":true},{"path":"b","status":"??"}]}""")
        assertEquals(listOf(true, false), c.files.map { it.viewed })
    }

    @Test fun clockTimeUsesGivenZone() {
        assertEquals("16:04", clockTime("2026-01-02T15:04:05.123456+00:00", ZoneOffset.ofHours(1)))
        assertEquals("", clockTime("nonsense")); assertEquals("", clockTime(null))
    }

    @Test fun imageSizeMath() {
        assertEquals(1600 to 1200, fitWithin(4000, 3000)); assertEquals(900 to 1600, fitWithin(1800, 3200))
        assertEquals(800 to 600, fitWithin(800, 600))
        assertEquals(1, sampleSize(1600, 900)); assertEquals(2, sampleSize(3200, 2000)); assertEquals(2, sampleSize(4000, 3000)); assertEquals(4, sampleSize(6400, 100))
        assertEquals("Look at this image: /u/a.jpg", withImageRef("", "/u/a.jpg"))
        assertEquals("fix this Look at this image: /u/a.jpg", withImageRef("fix this ", "/u/a.jpg"))
    }

    @Test fun uploadSignsRawBodyAndDispatchMapsErrors(): Unit = runBlocking {
        MockWebServer().use { srv ->
            srv.enqueue(MockResponse().setBody("""{"path":"/u/a.jpg","bytes":3}"""))
            srv.enqueue(MockResponse().setResponseCode(429).setBody("""{"error":"dispatch_limit"}"""))
            srv.enqueue(MockResponse().setResponseCode(403).setBody("""{"error":"autoapprove_disabled"}"""))
            val r = signer("p-read"); val w = signer("p-write")
            val c = BridgeClient(BridgeClient.checkBase(srv.url("/").toString()), r, w)
            val img = byteArrayOf(0xff.toByte(), 0xd8.toByte(), 0xff.toByte())
            assertEquals("/u/a.jpg", c.upload("p1", img).path)
            val up = srv.takeRequest()
            assertEquals("/v1/agents/p1/upload", up.path); assertEquals("p-write", up.getHeader("X-Key-Id"))
            assertEquals("image/jpeg", up.getHeader("Content-Type")); assertTrue(up.body.readByteArray().contentEquals(img))
            val sig = Base64.getDecoder().decode(up.getHeader("X-Sig"))
            val msg = signingString("POST", up.path!!, up.getHeader("X-Ts")!!.toLong(), up.getHeader("X-Nonce")!!, img)
            assertTrue(java.security.Signature.getInstance("SHA256withECDSA").run {
                initVerify(java.security.KeyFactory.getInstance("EC").generatePublic(java.security.spec.X509EncodedKeySpec(Base64.getDecoder().decode(w.publicKeyBase64)))); update(msg); verify(sig)
            })
            try { c.dispatch("fix", "go"); fail() } catch (e: BridgeException) { assertEquals(BridgeException.Kind.RateLimited, e.kind); assertTrue(e.message!!.contains("hour")) }
            try { c.setAutoApprove("p1", 5); fail() } catch (e: BridgeException) { assertTrue(e.message!!.contains("Auto-approve")) }
        }
    }

    @Test fun bluetoothSettingsDecode() {
        val r = BridgeJson.decodeFromString<SettingsReply>("""{"bluetooth_lid":{"available":true,"enabled":false}}""")
        assertEquals(BluetoothLid(true, false), r.bluetoothLid)
    }

    @Test fun batteryWarning() {
        val r = BridgeJson.decodeFromString<SettingsReply>("""{"bluetooth_lid":{"available":false,"enabled":false},"battery":{"available":true,"percent":24,"on_battery":true,"threshold":25,"state":"waiting"}}""")
        assertTrue(r.battery!!.warning!!.contains("24%"))
        assertNull(r.battery!!.copy(onBattery = false).warning)
    }

    @Test fun notesDecode() {
        val r = BridgeJson.decodeFromString<NotesReply>("""{"notes":[{"id":"ab12","time":"2026-12-18T17:30:00Z","text":"flaky test","from":"pc"}]}""")
        assertEquals("pc", r.notes.single().from)
    }

    @Test fun inboxMarksNewlyBlockedOrDoneUnread() {
        fun ag(id: String, st: String) = Agent(paneId = id, agentStatus = st)
        var box = Inbox().update(listOf(ag("a", "blocked"), ag("b", "working")))
        assertTrue(box.unread.isEmpty()) // first sighting is quiet
        box = box.update(listOf(ag("a", "blocked"), ag("b", "done")))
        assertEquals(setOf("b"), box.unread)
        box = box.update(listOf(ag("a", "working"), ag("b", "done"))).update(listOf(ag("a", "blocked"), ag("b", "done")))
        assertEquals(setOf("a", "b"), box.unread)
        box = box.markRead("a").togglePin("b")
        assertEquals(setOf("b"), box.unread)
        assertEquals(listOf("b", "a", "c"), box.sorted(listOf(ag("a", "idle"), ag("b", "idle"), ag("c", "idle"))).map { it.paneId })
        box = box.update(listOf(ag("a", "blocked")))
        assertTrue(box.unread.isEmpty() && box.pinned.isEmpty())
    }
}
