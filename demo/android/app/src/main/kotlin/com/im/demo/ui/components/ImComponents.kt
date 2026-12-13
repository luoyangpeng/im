package com.im.demo.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.im.demo.ui.theme.ImColors

/** 圆角方形头像，按 id 哈希着色 */
@Composable
fun ImAvatar(
    name: String,
    modifier: Modifier = Modifier,
    size: Dp = 40.dp,
    cornerRadius: Dp = 6.dp,
) {
    val letter = initialOf(name)
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(cornerRadius))
            .background(avatarColor(name)),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            letter,
            color = Color.White,
            fontSize = when {
                size.value >= 56 -> 22.sp
                size.value <= 36 -> 14.sp
                else -> 16.sp
            },
            fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold,
        )
    }
}

/** 未读角标（红色圆角 pill） */
@Composable
fun ImUnreadBadge(count: Int, muted: Boolean = false, modifier: Modifier = Modifier) {
    if (count <= 0) return
    val bg = if (muted) ImColors.TextTertiary else ImColors.Danger
    val label = if (count > 99) "99+" else count.toString()
    Box(
        modifier = modifier
            .clip(CircleShape)
            .background(bg)
            .padding(horizontal = 5.dp, vertical = 1.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(label, color = Color.White, fontSize = 10.sp, lineHeight = 14.sp)
    }
}

/** 会话列表搜索框样式 */
@Composable
fun ImSearchField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
) {
    BasicTextField(
        value = value,
        onValueChange = onValueChange,
        singleLine = true,
        textStyle = TextStyle(fontSize = 14.sp, color = ImColors.TextPrimary),
        cursorBrush = SolidColor(ImColors.Primary),
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(ImColors.BgFunction)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        decorationBox = { inner ->
            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.CenterStart) {
                if (value.isEmpty()) {
                    Text(placeholder, color = ImColors.TextTertiary, fontSize = 14.sp)
                }
                inner()
            }
        },
    )
}

/** 带搜索图标的搜索行 */
@Composable
fun ImSearchRow(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(8.dp))
            .background(ImColors.BgFunction)
            .padding(start = 10.dp, end = 4.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        Icon(
            Icons.Default.Search,
            contentDescription = null,
            tint = ImColors.TextTertiary,
            modifier = Modifier
                .size(20.dp)
                .align(Alignment.CenterStart),
        )
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = TextStyle(fontSize = 14.sp, color = ImColors.TextPrimary),
            cursorBrush = SolidColor(ImColors.Primary),
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 28.dp, end = 8.dp, top = 10.dp, bottom = 10.dp),
            decorationBox = { inner ->
                Box(Modifier.fillMaxWidth()) {
                    if (value.isEmpty()) {
                        Text(placeholder, color = ImColors.TextTertiary, fontSize = 14.sp)
                    }
                    inner()
                }
            },
        )
    }
}

/** 列表页顶栏标题行 */
@Composable
fun ImListHeader(
    title: String,
    modifier: Modifier = Modifier,
    trailing: @Composable (() -> Unit)? = null,
) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .background(Color.White)
            .padding(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Text(
            title,
            style = MaterialTheme.typography.titleMedium,
            color = ImColors.TextPrimary,
            modifier = Modifier.align(Alignment.CenterStart),
        )
        if (trailing != null) {
            Box(Modifier.align(Alignment.CenterEnd)) { trailing() }
        }
    }
}

/** 顶栏图标按钮（浅灰底） */
@Composable
fun ImHeaderIconButton(
    onClick: () -> Unit,
    content: @Composable () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .size(36.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(ImColors.BgFunction)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        content()
    }
}