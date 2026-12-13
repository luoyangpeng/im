package com.im.demo.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

/** TUIKit / 腾讯 IM Demo 对齐色板 */
object ImColors {
    val Primary = Color(0xFF1C66E5)
    val PrimaryDark = Color(0xFF1756C4)
    val PrimarySoft = Color(0x141C66E5)
    val BgApp = Color(0xFFE8EBF0)
    val BgFunction = Color(0xFFF3F4F6)
    val BgOperate = Color(0xFFF6F7F9)
    val BgChat = Color(0xFFF0F2F5)
    val BubbleSelf = Color(0xFF95EC69)
    val BubblePeer = Color(0xFFFFFFFF)
    val Stroke = Color(0x14000000)
    val TextPrimary = Color(0xE6000000)
    val TextSecondary = Color(0x99000000)
    val TextTertiary = Color(0x66000000)
    val Danger = Color(0xFFE54545)
    val Success = Color(0xFF2BA471)
    val CallBg = Color(0xFF14181F)
}

private val ImLightScheme = lightColorScheme(
    primary = ImColors.Primary,
    onPrimary = Color.White,
    primaryContainer = Color(0xFFE8F0FC),
    secondary = Color(0xFF4D8AEB),
    background = ImColors.BgApp,
    surface = Color.White,
    onSurface = ImColors.TextPrimary,
    onSurfaceVariant = ImColors.TextSecondary,
    error = ImColors.Danger,
    outline = ImColors.Stroke,
)

@Composable
fun ImDemoTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = ImLightScheme,
        content = content,
    )
}