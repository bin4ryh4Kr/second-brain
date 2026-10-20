package com.secondbrain.android.data

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HostPolicyTest {
    @Test fun privateHostsAllowCleartext() {
        listOf(
            "10.0.2.2", "192.168.1.20", "172.16.0.5", "172.31.255.1", "100.64.0.1", "100.101.102.103",
            "127.0.0.1", "localhost", "brain", "brain.tail1234.ts.net", "nas.local", "fd7a:115c:a1e0::1",
        ).forEach { assertTrue(it, HostPolicy.isPrivateHost(it)) }
    }

    @Test fun publicHostsDoNot() {
        listOf("8.8.8.8", "172.32.0.1", "100.128.0.1", "100.63.0.1", "example.com", "brain.example.org", "2001:4860::8888")
            .forEach { assertFalse(it, HostPolicy.isPrivateHost(it)) }
    }

    @Test fun checkRejectsPublicHttpButAllowsHttps() {
        assertTrue(HostPolicy.check("http://100.88.1.2:7777").isSuccess)
        assertTrue(HostPolicy.check("https://brain.example.org").isSuccess)
        assertTrue(HostPolicy.check("http://brain.example.org").isFailure)
        assertTrue(HostPolicy.check("not a url").isFailure)
    }
}

class TokenTest {
    private val t = "5505" + "a".repeat(56) + "13c6"

    @org.junit.Test fun cleansPastedTokens() {
        org.junit.Assert.assertEquals(t, cleanToken(t))
        org.junit.Assert.assertEquals(t, cleanToken("BRAIN_TOKEN=$t\n"))
        org.junit.Assert.assertEquals(t, cleanToken(" ​$t ‎ "))
        org.junit.Assert.assertTrue(tokenFingerprint(t).startsWith("64 characters · 5505…13c6 · check "))
        // One changed character in the middle changes the check.
        org.junit.Assert.assertNotEquals(tokenCheck(t), tokenCheck(t.replaceRange(30, 31, "b")))
        org.junit.Assert.assertEquals("2cf24d", tokenCheck("hello"))
    }

    @org.junit.Test fun readsPairingCodes() {
        val c = parsePairing("secondbrain://pair?url=http%3A%2F%2F100.102.37.152%3A7777&token=$t")
        org.junit.Assert.assertEquals(ServerConfig("http://100.102.37.152:7777", t), c)
        org.junit.Assert.assertNull(parsePairing("https://example.com/?url=http://x&token=$t"))
        org.junit.Assert.assertNull(parsePairing("secondbrain://pair?url=javascript:alert(1)&token=$t"))
        org.junit.Assert.assertNull(parsePairing("not a code"))
    }
}
