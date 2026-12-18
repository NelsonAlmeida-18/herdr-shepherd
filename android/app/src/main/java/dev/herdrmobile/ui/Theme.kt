package dev.herdrmobile.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.filled.HelpOutline
import androidx.compose.material.icons.filled.PanTool
import androidx.compose.material.icons.filled.PauseCircle
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.herdrmobile.bridge.Risk
import dev.herdrmobile.bridge.Status

/** One interactive tint (indigo). Status hues stay off it so "tappable" and "state" never blur. */
private val Light = lightColorScheme(
    primary = Color(0xFF4F46E5), onPrimary = Color.White, primaryContainer = Color(0xFFE0E0FF), onPrimaryContainer = Color(0xFF1B1664),
    background = Color(0xFFF4F4F9), surface = Color(0xFFF4F4F9), surfaceContainer = Color.White, surfaceContainerHigh = Color(0xFFEDEDF5),
    onSurface = Color(0xFF16161D), onSurfaceVariant = Color(0xFF5B5B6B), outlineVariant = Color(0xFFDADAE6),
)
private val Dark = darkColorScheme(
    primary = Color(0xFF9DA3FF), onPrimary = Color(0xFF14124F), primaryContainer = Color(0xFF3A36A6), onPrimaryContainer = Color(0xFFE0E0FF),
    background = Color(0xFF0E0E14), surface = Color(0xFF0E0E14), surfaceContainer = Color(0xFF1A1A24), surfaceContainerHigh = Color(0xFF24242F),
    onSurface = Color(0xFFEDEDF5), onSurfaceVariant = Color(0xFFA9A9BB), outlineVariant = Color(0xFF2E2E3C),
)

@Composable
fun HerdrTheme(content: @Composable () -> Unit) =
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) Dark else Light, content = content)

val Status.color: Color
    @Composable get() {
        val dark = isSystemInDarkTheme()
        return when (this) {
            Status.Blocked -> if (dark) Color(0xFFFB923C) else Color(0xFFC2410C)
            Status.Working -> if (dark) Color(0xFF2DD4BF) else Color(0xFF0F766E)
            Status.Done -> if (dark) Color(0xFF4ADE80) else Color(0xFF15803D)
            else -> MaterialTheme.colorScheme.onSurfaceVariant
        }
    }

val Risk.color: Color
    @Composable get() = when (level) {
        "high" -> MaterialTheme.colorScheme.error
        "medium" -> Status.Blocked.color
        else -> Status.Done.color
    }

/** Risk is never color-only: it has an icon and a "<Level> risk" label. */
val Risk.label get() = level.replaceFirstChar { it.uppercase() } + " risk"

val Risk.icon: ImageVector
    get() = when (level) {
        "high" -> Icons.Filled.Error
        "medium" -> Icons.Filled.Warning
        else -> Icons.Filled.CheckCircle
    }

/** Status is never color-only: each has its own icon and a text label. */
val Status.icon: ImageVector
    get() = when (this) {
        Status.Blocked -> Icons.Filled.PanTool
        Status.Working -> Icons.Filled.Settings
        Status.Done -> Icons.Filled.CheckCircle
        Status.Idle -> Icons.Filled.PauseCircle
        Status.Unknown -> Icons.Filled.HelpOutline
    }

@Composable
fun StatusGlyph(status: Status) {
    Box(
        Modifier.size(40.dp).clip(RoundedCornerShape(12.dp)).background(status.color.copy(alpha = 0.16f)),
        contentAlignment = Alignment.Center,
    ) { Icon(status.icon, contentDescription = null, tint = status.color, modifier = Modifier.size(22.dp)) }
}

@Composable
fun StatusPill(status: Status) {
    Row(
        Modifier.clip(CircleShape).background(status.color.copy(alpha = 0.14f)).padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(status.icon, contentDescription = null, tint = status.color, modifier = Modifier.size(16.dp))
        Text(status.label, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Medium)
    }
}

const val MAX_LINES = 2000

/** Terminal text on a card, with a way to pull in earlier scrollback. */
@Composable
fun ScreenCard(text: String, older: Boolean, loadMore: () -> Unit) {
    Column(
        Modifier.padding(12.dp).clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surfaceContainer).padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (older) TextButton(onClick = loadMore) { Text("Load earlier history") }
        SelectionContainer {
            Text(text.trim().ifEmpty { " " }, fontFamily = FontFamily.Monospace, fontSize = 12.sp, lineHeight = 17.sp)
        }
    }
}
