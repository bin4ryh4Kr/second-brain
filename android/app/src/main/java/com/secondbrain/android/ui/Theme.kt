package com.secondbrain.android.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CutCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Text
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * Design tokens. Colours come from the theme chosen on the brain server
 * (GET /api/themes), so one choice restyles the web, Mac and Android apps;
 * the defaults are the original "Neon Command" theme. Reading a colour in a
 * composable subscribes to [Neon.palette], so a theme change recomposes.
 */
data class Palette(
    val void: Long = 0xFF05060B, val base: Long = 0xFF090B14, val panel: Long = 0xFF0E1120,
    val raised: Long = 0xFF151A2E, val line: Long = 0xFF23294A,
    val cyan: Long = 0xFF00E5FF, val magenta: Long = 0xFFFF2BD6, val violet: Long = 0xFF8B5CF6,
    val lime: Long = 0xFF3DFF8A, val amber: Long = 0xFFFFB020, val red: Long = 0xFFFF3B5C, val blue: Long = 0xFF3D7BFF,
    val text: Long = 0xFFE6ECFF, val dim: Long = 0xFF8A93B8, val faint: Long = 0xFF4A5278,
    val dark: Boolean = true, val glow: Boolean = true, val chamfer: Boolean = true,
) { companion object }

object Neon {
    var palette by androidx.compose.runtime.mutableStateOf(Palette())

    val Void get() = Color(palette.void)
    val Base get() = Color(palette.base)
    val Panel get() = Color(palette.panel)
    val Raised get() = Color(palette.raised)
    val Line get() = Color(palette.line)

    val Cyan get() = Color(palette.cyan)
    val Magenta get() = Color(palette.magenta)
    val Violet get() = Color(palette.violet)
    val Lime get() = Color(palette.lime)
    val Amber get() = Color(palette.amber)
    val Red get() = Color(palette.red)
    val Periwinkle get() = Color(palette.blue).copy(alpha = 0.85f).compositeOver(Color(palette.text))

    val Text get() = Color(palette.text)
    val Dim get() = Color(palette.dim)
    val Faint get() = Color(palette.faint)

    val Mono = FontFamily.Monospace

    fun accentFor(folder: String?): Color = when (folder) {
        "feed" -> Cyan
        "ideas" -> Amber
        "agents" -> Violet
        "inbox" -> Lime
        "reports" -> Magenta
        "chats", "clips" -> Color(palette.blue)
        "email" -> Magenta
        "daily" -> Amber
        else -> Periwinkle
    }
}

/** Top-left and bottom-right corners cut, like the Mac app's Chamfer; rounded for themes without it. */
fun chamfer(cut: Dp): androidx.compose.foundation.shape.CornerBasedShape =
    if (Neon.palette.chamfer) CutCornerShape(topStart = cut, topEnd = 0.dp, bottomEnd = cut, bottomStart = 0.dp)
    else androidx.compose.foundation.shape.RoundedCornerShape(minOf(cut.value * 0.8f, 14f).dp)

@Composable
private fun neonColors() = (if (Neon.palette.dark) darkColorScheme() else androidx.compose.material3.lightColorScheme()).copy(
    primary = Neon.Cyan, onPrimary = Neon.Void,
    primaryContainer = Neon.Cyan.copy(alpha = 0.18f).compositeOver(Neon.Panel), onPrimaryContainer = Neon.Cyan,
    secondary = Neon.Magenta, onSecondary = Neon.Void,
    secondaryContainer = Neon.Magenta.copy(alpha = 0.18f).compositeOver(Neon.Panel), onSecondaryContainer = Neon.Magenta,
    tertiary = Neon.Lime, onTertiary = Neon.Void,
    background = Neon.Base, onBackground = Neon.Text,
    surface = Neon.Base, onSurface = Neon.Text,
    surfaceVariant = Neon.Panel, onSurfaceVariant = Neon.Dim,
    surfaceContainerLowest = Neon.Void, surfaceContainerLow = Neon.Panel, surfaceContainer = Neon.Panel,
    surfaceContainerHigh = Neon.Raised, surfaceContainerHighest = Neon.Raised,
    outline = Neon.Line, outlineVariant = Neon.Line,
    error = Neon.Red, onError = Neon.Void,
)

private fun neonShapes() = Shapes(
    extraSmall = CutCornerShape(4.dp), small = chamfer(8.dp), medium = chamfer(12.dp),
    large = chamfer(16.dp), extraLarge = chamfer(20.dp),
)

private val NeonType = Typography().run {
    copy(
        headlineMedium = headlineMedium.copy(fontWeight = FontWeight.Black, letterSpacing = 1.5.sp),
        headlineSmall = headlineSmall.copy(fontWeight = FontWeight.ExtraBold, letterSpacing = 1.sp),
        // Screen titles: monospace HUD style.
        titleLarge = titleLarge.copy(fontFamily = Neon.Mono, fontWeight = FontWeight.Black, letterSpacing = 2.sp, fontSize = 20.sp),
        labelLarge = labelLarge.copy(fontFamily = Neon.Mono, fontWeight = FontWeight.Bold, letterSpacing = 1.sp),
        labelMedium = labelMedium.copy(fontFamily = Neon.Mono, fontWeight = FontWeight.SemiBold, letterSpacing = 1.4.sp),
        labelSmall = labelSmall.copy(fontFamily = Neon.Mono, letterSpacing = 1.sp),
        bodySmall = bodySmall.copy(fontFamily = Neon.Mono, fontSize = 11.sp),
    )
}

@Composable
fun BrainTheme(content: @Composable () -> Unit) =
    MaterialTheme(colorScheme = neonColors(), shapes = neonShapes(), typography = NeonType) {
        // Screens sit on transparent Scaffolds over the backdrop, which would
        // otherwise leave plain Text in the default black.
        androidx.compose.runtime.CompositionLocalProvider(androidx.compose.material3.LocalContentColor provides Neon.Text, content = content)
    }

/** Builds a palette from a server theme ({"colors": {"primary": "#RRGGBB", …}}). */
fun Palette.Companion.from(t: com.secondbrain.android.data.ThemeInfo): Palette {
    val d = Palette()
    fun c(key: String, def: Long) = t.colors[key]?.removePrefix("#")?.toLongOrNull(16)?.let { 0xFF000000 or it } ?: def
    return Palette(
        void = c("void", d.void), base = c("base", d.base), panel = c("panel", d.panel), raised = c("raised", d.raised),
        line = c("line", d.line), cyan = c("primary", d.cyan), magenta = c("secondary", d.magenta),
        violet = c("tertiary", d.violet), lime = c("success", d.lime), amber = c("warning", d.amber),
        red = c("danger", d.red), blue = c("info", d.blue), text = c("text", d.text), dim = c("dim", d.dim),
        faint = c("faint", d.faint), dark = t.dark, glow = t.glow, chamfer = t.shape == "chamfer",
    )
}

// ---- Signature components

/** Glow halo behind an element (draws a blurred coloured shadow). */
fun Modifier.glow(color: Color, radius: Dp = 10.dp, shape: androidx.compose.ui.graphics.Shape = chamfer(8.dp)) =
    if (Neon.palette.glow) shadow(radius, shape, clip = false, ambientColor = color, spotColor = color) else this

/** Dark gradient panel with hairline neon edge and a bright corner tick. */
fun Modifier.neonPanel(accent: Color = Neon.Cyan, cut: Dp = 14.dp) = this
    .background(Brush.verticalGradient(listOf(Neon.Panel, Neon.Base)), chamfer(cut))
    .border(1.dp, accent.copy(alpha = 0.25f), chamfer(cut))
    .drawBehind {
        if (!Neon.palette.chamfer) return@drawBehind
        val c = cut.toPx()
        val tick = Path().apply {
            moveTo(0f, c + 10.dp.toPx()); lineTo(0f, c); lineTo(c, 0f); lineTo(c + 18.dp.toPx(), 0f)
        }
        drawPath(tick, accent.copy(alpha = 0.35f), style = Stroke(width = 6.dp.toPx()))
        drawPath(tick, accent, style = Stroke(width = 2.dp.toPx()))
    }

/** "// SECTION" monospace label. */
@Composable
fun HudLabel(text: String, color: Color = Neon.Dim, modifier: Modifier = Modifier) = Text(
    "// " + text.uppercase(), modifier = modifier, color = color,
    style = TextStyle(fontFamily = Neon.Mono, fontWeight = FontWeight.SemiBold, fontSize = 11.sp, letterSpacing = 1.6.sp),
)

/** Solid accent tile with a dark glyph — the nav/agent icon style. */
@Composable
fun IconTile(icon: ImageVector, color: Color, size: Dp = 32.dp) = Box(
    Modifier.size(size).glow(color, 6.dp, chamfer(size * 0.22f)).background(color, chamfer(size * 0.22f)),
    contentAlignment = Alignment.Center,
) { Icon(icon, null, tint = Neon.Void, modifier = Modifier.size(size * 0.55f)) }

/** Faint grid + colour wash behind every screen. */
@Composable
fun GridBackdrop(content: @Composable BoxScope.() -> Unit) = Box(
    Modifier.fillMaxSize().background(Neon.Base),
) {
    if (Neon.palette.glow) Canvas(Modifier.fillMaxSize()) {
        val step = 32.dp.toPx()
        val line = Neon.Cyan.copy(alpha = 0.04f)
        var x = 0f
        while (x < size.width) { drawLine(line, Offset(x, 0f), Offset(x, size.height)); x += step }
        var y = 0f
        while (y < size.height) { drawLine(line, Offset(0f, y), Offset(size.width, y)); y += step }
        drawRect(Brush.radialGradient(listOf(Neon.Violet.copy(alpha = 0.12f), Color.Transparent),
            center = Offset(size.width, 0f), radius = size.width * 1.1f))
        drawRect(Brush.radialGradient(listOf(Neon.Cyan.copy(alpha = 0.07f), Color.Transparent),
            center = Offset(0f, size.height), radius = size.width))
    }
    content()
}

/** Transparent top bar so the grid backdrop shows through. */
@androidx.compose.material3.ExperimentalMaterial3Api
@Composable
fun neonBarColors() = androidx.compose.material3.TopAppBarDefaults.topAppBarColors(
    containerColor = Color.Transparent, scrolledContainerColor = Neon.Void.copy(alpha = 0.92f),
    titleContentColor = Neon.Text, actionIconContentColor = Neon.Cyan, navigationIconContentColor = Neon.Cyan,
)
