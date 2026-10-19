package com.secondbrain.android.data

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * Cleartext HTTP is only acceptable to hosts that can't be on the public
 * internet: the brain is meant to be reached over Tailscale or the LAN.
 * See res/xml/network_security_config.xml for why this lives in code.
 */
object HostPolicy {
    fun isPrivateHost(host: String): Boolean {
        val h = host.lowercase().trimEnd('.')
        if (h == "localhost" || h.endsWith(".ts.net") || h.endsWith(".local") || h.endsWith(".internal")) return true
        if (!h.contains('.') && !h.contains(':')) return true // MagicDNS / LAN short name
        val v4 = h.split('.').mapNotNull { it.toIntOrNull() }
        if (v4.size == 4 && h.count { it == '.' } == 3) {
            val (a, b) = v4
            return a == 10 || a == 127 ||
                (a == 172 && b in 16..31) ||
                (a == 192 && b == 168) ||
                (a == 169 && b == 254) ||
                (a == 100 && b in 64..127) // Tailscale CGNAT 100.64.0.0/10
        }
        val v6 = h.removePrefix("[").removeSuffix("]")
        return v6 == "::1" || v6.startsWith("fd7a:115c:a1e0:") || // Tailscale ULA
            v6.startsWith("fd") || v6.startsWith("fc") || v6.startsWith("fe80:")
    }

    /** Returns a parsed URL, or an error message explaining why it's not allowed. */
    fun check(raw: String): Result<HttpUrl> {
        val url = raw.trim().toHttpUrlOrNull()
            ?: return Result.failure(IllegalArgumentException("Not a valid http(s) URL: $raw"))
        if (!url.isHttps && !isPrivateHost(url.host)) {
            return Result.failure(
                SecurityException("${url.host} is a public host — use https://, or a Tailscale/LAN address for http://")
            )
        }
        return Result.success(url)
    }
}
