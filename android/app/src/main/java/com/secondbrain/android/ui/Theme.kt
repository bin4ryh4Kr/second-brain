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
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** "Neon Command" tokens, shared in spirit with the macOS app's Theme.swift. */
object Neon {
    val Void = Color(0xFF05060B)
    val Base = Color(0xFF090B14)
    val Panel = Color(0xFF0E1120)
    val Raised = Color(0xFF151A2E)
    val Line = Color(0xFF23294A)

    val Cyan = Color(0xFF00E5FF)
    val Magenta = Color(0xFFFF2BD6)
    val Violet = Color(0xFF8B5CF6)
    val Lime = Color(0xFF3DFF8A)
    val Amber = Color(0xFFFFB020)
    val Red = Color(0xFFFF3B5C)
    val Periwinkle = Color(0xFF9AA8FF)

    val Text = Color(0xFFE6ECFF)
    val Dim = Color(0xFF8A93B8)
    val Faint = Color(0xFF4A5278)

    val Mono = FontFamily.Monospace

    fun accentFor(folder: String?): Color = when (folder) {
        "feed" -> Cyan
        "ideas" -> Amber
        "agents" -> Violet
        "inbox" -> Lime
        "reports" -> Magenta
        "chats" -> Color(0xFF3D7BFF)
        else -> Periwinkle
    }
}

/** Top-left and bottom-right corners cut, like the Mac app's Chamfer. */
fun chamfer(cut: Dp) = CutCornerShape(topStart = cut, topEnd = 0.dp, bottomEnd = cut, bottomStart = 0.dp)

private val NeonColors = darkColorScheme(
    primary = Neon.Cyan, onPrimary = Neon.Void,
    primaryContainer = Color(0xFF003A44), onPrimaryContainer = Neon.Cyan,
    secondary = Neon.Magenta, onSecondary = Neon.Void,
    secondaryContainer = Color(0xFF3A0F35), onSecondaryContainer = Neon.Magenta,
    tertiary = Neon.Lime, onTertiary = Neon.Void,
    background = Neon.Base, onBackground = Neon.Text,
    surface = Neon.Base, onSurface = Neon.Text,
    surfaceVariant = Neon.Panel, onSurfaceVariant = Neon.Dim,
    surfaceContainerLowest = Neon.Void, surfaceContainerLow = Neon.Panel, surfaceContainer = Neon.Panel,
    surfaceContainerHigh = Neon.Raised, surfaceContainerHighest = Neon.Raised,
    outline = Neon.Line, outlineVariant = Neon.Line,
    error = Neon.Red, onError = Neon.Void,
)

private val NeonShapes = Shapes(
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

/** Always dark: the neon palette is the brand. */
@Composable
fun BrainTheme(content: @Composable () -> Unit) =
    MaterialTheme(colorScheme = NeonColors, shapes = NeonShapes, typography = NeonType, content = content)

// ---- Signature components

/** Glow halo behind an element (draws a blurred coloured shadow). */
fun Modifier.glow(color: Color, radius: Dp = 10.dp, shape: androidx.compose.ui.graphics.Shape = chamfer(8.dp)) =
    shadow(radius, shape, clip = false, ambientColor = color, spotColor = color)

/** Dark gradient panel with hairline neon edge and a bright corner tick. */
fun Modifier.neonPanel(accent: Color = Neon.Cyan, cut: Dp = 14.dp) = this
    .background(Brush.verticalGradient(listOf(Neon.Panel, Neon.Base)), chamfer(cut))
    .border(1.dp, accent.copy(alpha = 0.25f), chamfer(cut))
    .drawBehind {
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
    Canvas(Modifier.fillMaxSize()) {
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
