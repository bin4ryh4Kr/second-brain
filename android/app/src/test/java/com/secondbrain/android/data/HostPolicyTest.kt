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
