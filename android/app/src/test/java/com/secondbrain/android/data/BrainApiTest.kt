package com.secondbrain.android.data

import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class BrainApiTest {
    private val server = MockWebServer()
    private lateinit var api: BrainApi

    @Before fun setUp() {
        server.start()
        api = BrainApi({ ServerConfig(server.url("/").toString().trimEnd('/'), "secret") })
    }

    @After fun tearDown() = server.shutdown()

    @Test fun chatStreamsDeltasThenDone() = runTest {
        server.enqueue(MockResponse().setBody(
            """{"delta":"Hel"}
              |{"delta":"lo"}
              |{"done":true,"answer":"Hello","sources":[{"path":"a.md","title":"A"}]}
              |""".trimMargin()
        ))
        val chunks = api.chat(listOf(ChatMessage("user", "hi"))).toList()
        assertEquals(listOf("Hel", "lo"), chunks.mapNotNull { it.delta })
        assertTrue(chunks.last().done)
        assertEquals("a.md", chunks.last().sources.single().path)

        val req = server.takeRequest()
        assertEquals("/api/chat", req.path)
        assertEquals("Bearer secret", req.getHeader("Authorization"))
    }

    @Test fun notePathSegmentsAreEncoded() = runTest {
        server.enqueue(MockResponse().setBody("""{"note":{"path":"feed/a b.md","tags":null},"backlinks":null}"""))
        val r = api.note("feed/a b.md")
        assertEquals("/api/notes/feed/a%20b.md", server.takeRequest().path)
        assertTrue(r.note.tags.isEmpty()) // Go's null slice → default
    }

    @Test fun resolveMissingIsNull() = runTest {
        server.enqueue(MockResponse().setResponseCode(404).setBody("""{"error":"no note named x"}"""))
        assertNull(api.resolve("x"))
    }

    @Test fun errorsCarryServerMessage() = runTest {
        server.enqueue(MockResponse().setResponseCode(409).setBody("""{"error":"agent already running"}"""))
        val e = runCatching { api.runAgent("Oracle") }.exceptionOrNull() as ApiException
        assertEquals(409, e.status)
        assertEquals("agent already running", e.message)
    }

    @Test fun chatSendsImagesOnlyWhenPresent() = runTest {
        server.enqueue(MockResponse().setBody("""{"done":true,"answer":"a bike"}""" + "\n"))
        api.chat(listOf(ChatMessage("user", "earlier"), ChatMessage("user", "what is this?", listOf("aGVsbG8=")))).toList()
        val body = server.takeRequest().body.readUtf8()
        assertTrue(body, body.contains(""""images":["aGVsbG8="]"""))
        assertEquals("text-only turns carry no images key", 1, Regex("images").findAll(body).count())
    }

    @Test fun captureSendsAttachments() = runTest {
        server.enqueue(MockResponse().setResponseCode(201).setBody("""{"path":"inbox/x.md","title":"Photo"}"""))
        val n = api.capture("", "android", listOf(Attachment("memo.m4a", "audio/mp4", "AAAA")))
        assertEquals("inbox/x.md", n.path)
        val body = server.takeRequest().body.readUtf8()
        assertTrue(body, body.contains(""""attachments":[{"name":"memo.m4a","type":"audio/mp4","data":"AAAA"}]"""))
    }

    @Test fun modelsRoundTrip() = runTest {
        val json = """{"chat_model":"qwen3:4b-instruct","vision_model":"","vision_active":"","embed_model":"nomic-embed-text",
            |"models":[{"name":"qwen3-vl:4b","size":3295636135,"capabilities":["completion","vision"]},
            |{"name":"nomic-embed-text:latest","size":274302450,"capabilities":["embedding"]}]}""".trimMargin()
        server.enqueue(MockResponse().setBody(json))
        val m = api.models()
        assertTrue(m.models.first().can("vision"))
        assertEquals("qwen3-vl:4b · 3.3 GB", m.models.first().label)

        server.enqueue(MockResponse().setBody(json.replace(""""vision_model":""""", """"vision_model":"qwen3-vl:4b"""")))
        api.setModels("qwen3:4b-instruct", "qwen3-vl:4b")
        server.takeRequest()
        val put = server.takeRequest()
        assertEquals("PUT", put.method)
        assertEquals("""{"chat_model":"qwen3:4b-instruct","vision_model":"qwen3-vl:4b"}""", put.body.readUtf8())
    }

    @Test fun badModelChoiceShowsServerReason() = runTest {
        server.enqueue(MockResponse().setResponseCode(400).setBody("""{"error":"invalid: \"nomic-embed-text\" can't chat (it's an embedding model)"}"""))
        val e = runCatching { api.setModels("nomic-embed-text", "") }.exceptionOrNull() as ApiException
        assertTrue(e.message!!, e.message!!.contains("can't chat"))
    }
}
