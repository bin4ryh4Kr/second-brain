package com.secondbrain.android.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp

/**
 * A small Markdown renderer for vault notes: headings, lists, task lists,
 * quotes, code fences, rules, and inline bold/italic/code/links/[[wikilinks]].
 * Enough for notes the agents write; not a full CommonMark implementation.
 */
@Composable
fun MarkdownText(markdown: String, onWikiLink: (String) -> Unit, modifier: Modifier = Modifier) {
    val blocks = remember(markdown) { parseBlocks(markdown) }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        blocks.forEach { block -> BlockView(block, onWikiLink) }
    }
}

private sealed interface Block {
    data class Heading(val level: Int, val text: String) : Block
    data class Paragraph(val text: String) : Block
    data class ListItem(val indent: Int, val marker: String, val text: String) : Block
    data class Quote(val text: String) : Block
    data class Code(val text: String) : Block
    data class Embed(val path: String) : Block
    data object Rule : Block
}

// ![[attachments/photo.jpg]], Obsidian's embed syntax. Note embeds (.md) stay text.
private val embedRe = Regex("""^!\[\[([^\]|]+)(?:\|[^\]]*)?]]$""")

private val listRe = Regex("""^(\s*)([-*+]|\d+[.)])\s+(.*)$""")
private val headingRe = Regex("""^(#{1,6})\s+(.*)$""")

private fun parseBlocks(md: String): List<Block> {
    val out = mutableListOf<Block>()
    val para = StringBuilder()
    fun flush() {
        if (para.isNotBlank()) out += Block.Paragraph(para.toString().trim())
        para.clear()
    }
    val lines = md.lines()
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val trimmed = line.trim()
        when {
            trimmed.startsWith("```") -> {
                flush()
                val code = StringBuilder()
                i++
                while (i < lines.size && !lines[i].trim().startsWith("```")) code.appendLine(lines[i++])
                out += Block.Code(code.toString().trimEnd())
            }
            trimmed.isEmpty() -> flush()
            embedRe.matches(trimmed) && !trimmed.contains(".md") -> {
                flush()
                val target = embedRe.find(trimmed)!!.groupValues[1].trim()
                out += Block.Embed(if ('/' in target) target else "attachments/$target")
            }
            trimmed.matches(Regex("""^([-*_])(\s*\1){2,}$""")) -> { flush(); out += Block.Rule }
            headingRe.matches(trimmed) -> {
                flush()
                val m = headingRe.find(trimmed)!!
                out += Block.Heading(m.groupValues[1].length, m.groupValues[2])
            }
            trimmed.startsWith(">") -> { flush(); out += Block.Quote(trimmed.removePrefix(">").trim()) }
            listRe.matches(line) -> {
                flush()
                val m = listRe.find(line)!!
                out += Block.ListItem(m.groupValues[1].length / 2, m.groupValues[2], m.groupValues[3])
            }
            else -> para.append(if (para.isEmpty()) trimmed else " $trimmed")
        }
        i++
    }
    flush()
    return out
}

@Composable
private fun BlockView(block: Block, onWikiLink: (String) -> Unit) {
    val type = MaterialTheme.typography
    when (block) {
        is Block.Heading -> Text(
            inline(block.text, onWikiLink),
            style = when (block.level) { 1 -> type.headlineSmall; 2 -> type.titleLarge; else -> type.titleMedium },
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.padding(top = 4.dp),
        )
        is Block.Paragraph -> Text(inline(block.text, onWikiLink), style = type.bodyLarge)
        is Block.ListItem -> Row(Modifier.padding(start = (block.indent * 16).dp)) {
            val task = Regex("""^\[([ xX])]\s+(.*)$""").find(block.text)
            val bullet = when {
                task != null -> if (task.groupValues[1] == " ") "☐" else "☑"
                block.marker.first().isDigit() -> block.marker
                else -> "•"
            }
            Text(bullet, style = type.bodyLarge, modifier = Modifier.width(24.dp))
            val body = task?.groupValues?.get(2) ?: block.text
            Text(
                inline(body, onWikiLink),
                style = type.bodyLarge,
                textDecoration = if (task != null && task.groupValues[1] != " ") TextDecoration.LineThrough else null,
            )
        }
        is Block.Quote -> Row {
            Box(Modifier.width(3.dp).padding(vertical = 2.dp).background(MaterialTheme.colorScheme.primary))
            Text(
                inline(block.text, onWikiLink), style = type.bodyLarge, fontStyle = FontStyle.Italic,
                modifier = Modifier.padding(start = 12.dp),
            )
        }
        is Block.Code -> Text(
            block.text,
            fontFamily = FontFamily.Monospace,
            style = type.bodySmall,
            modifier = Modifier.fillMaxWidth()
                .background(MaterialTheme.colorScheme.surfaceVariant, RoundedCornerShape(8.dp))
                .horizontalScroll(rememberScrollState())
                .padding(12.dp),
        )
        is Block.Embed -> VaultAttachment(block.path)
        Block.Rule -> HorizontalDivider()
    }
}

// [[target|alias]] · [text](url) · `code` · **bold** · *italic* / _italic_
private val inlineRe = Regex("""\[\[([^\]|]+)(?:\|([^\]]+))?]]|\[([^\]]+)]\(([^)\s]+)\)|`([^`]+)`|\*\*([^*]+)\*\*|\*([^*]+)\*|\b_([^_]+)_\b""")

@Composable
private fun inline(text: String, onWikiLink: (String) -> Unit): AnnotatedString {
    val primary = MaterialTheme.colorScheme.primary
    val codeBg = MaterialTheme.colorScheme.surfaceVariant
    val uri = LocalUriHandler.current
    val linkStyle = TextLinkStyles(SpanStyle(color = primary, fontWeight = FontWeight.Medium))
    return buildAnnotatedString {
        var last = 0
        for (m in inlineRe.findAll(text)) {
            append(text.substring(last, m.range.first))
            val g = m.groupValues
            when {
                g[1].isNotEmpty() -> {
                    val target = g[1].trim()
                    withLink(LinkAnnotation.Clickable("wiki:$target", linkStyle) { onWikiLink(target) }) {
                        append(g[2].ifEmpty { target })
                    }
                }
                g[3].isNotEmpty() -> withLink(
                    LinkAnnotation.Clickable("url:${g[4]}", TextLinkStyles(SpanStyle(color = primary, textDecoration = TextDecoration.Underline))) {
                        runCatching { uri.openUri(g[4]) }
                    }
                ) { append(g[3]) }
                g[5].isNotEmpty() -> withStyle(SpanStyle(fontFamily = FontFamily.Monospace, background = codeBg)) { append(g[5]) }
                g[6].isNotEmpty() -> withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(g[6]) }
                g[7].isNotEmpty() -> withStyle(SpanStyle(fontStyle = FontStyle.Italic)) { append(g[7]) }
                g[8].isNotEmpty() -> withStyle(SpanStyle(fontStyle = FontStyle.Italic)) { append(g[8]) }
            }
            last = m.range.last + 1
        }
        append(text.substring(last))
    }
}

/** Renders FTS snippets, where matched terms arrive wrapped in **…**. */
@Composable
fun highlighted(snippet: String): AnnotatedString {
    val hl = SpanStyle(fontWeight = FontWeight.Bold, background = MaterialTheme.colorScheme.primary.copy(alpha = 0.15f))
    return buildAnnotatedString {
        snippet.split("**").forEachIndexed { i, part ->
            if (i % 2 == 1) withStyle(hl) { append(part) } else append(part)
        }
    }
}

