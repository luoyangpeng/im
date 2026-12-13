package com.im.demo.ui.components

import androidx.compose.ui.graphics.Color
import org.json.JSONObject

/** 头像多彩底色（与 demo/web format.ts 一致） */
private val AvatarPalette = listOf(
    Color(0xFF1C66E5),
    Color(0xFF07C160),
    Color(0xFFFF8F1F),
    Color(0xFFFA5151),
    Color(0xFF8A64E5),
    Color(0xFF00B8A9),
    Color(0xFFED7B2F),
    Color(0xFF2B87DB),
)

fun avatarColor(id: String): Color {
    if (id.isEmpty()) return AvatarPalette[0]
    var hash = 0
    for (ch in id) {
        hash = (hash * 31 + ch.code) ushr 0
    }
    return AvatarPalette[hash % AvatarPalette.size]
}

/** 取用户 ID 首字母作为头像占位 */
fun initialOf(id: String): String =
  id.removePrefix("u_").firstOrNull()?.uppercaseChar()?.toString() ?: "?"

/** 会话列表最后一条消息摘要 */
fun msgPreview(summary: JSONObject?): String {
    if (summary == null) return ""
    if (summary.optString("status") == "revoked") return "[消息已撤回]"
    return when (summary.optInt("msg_type")) {
        1 -> summary.optString("text").ifEmpty { "[文本]" }
        2 -> "[图片]"
        3 -> "[语音]"
        4 -> "[视频]"
        5 -> "[文件]"
        6 -> "[位置]"
        7 -> "[表情]"
        else -> "[自定义消息]"
    }
}

/** 会话时间：今天 HH:mm / 昨天 / MM-DD */
fun formatTime(iso: String): String {
    if (iso.isEmpty()) return ""
    return try {
        val normalized = (if (iso.contains("T")) iso else iso.replace(" ", "T")).let {
            if (it.endsWith("Z") || it.contains("+")) it else "${it}Z"
        }
        val local = java.time.OffsetDateTime.parse(normalized)
            .atZoneSameInstant(java.time.ZoneId.systemDefault())
        val now = java.time.LocalDate.now()
        val date = local.toLocalDate()
        when (date) {
            now -> "%02d:%02d".format(local.hour, local.minute)
            now.minusDays(1) -> "昨天"
            else -> if (date.year == now.year) "%02d-%02d".format(date.monthValue, date.dayOfMonth)
            else "%d-%02d-%02d".format(date.year, date.monthValue, date.dayOfMonth)
        }
    } catch (_: Exception) {
        ""
    }
}

/** 聊天消息时间（HH:mm） */
fun formatMsgTime(iso: String): String {
    if (iso.isEmpty()) return ""
    return try {
        val normalized = (if (iso.contains("T")) iso else iso.replace(" ", "T")).let {
            if (it.endsWith("Z") || it.contains("+")) it else "${it}Z"
        }
        val local = java.time.OffsetDateTime.parse(normalized)
            .atZoneSameInstant(java.time.ZoneId.systemDefault())
        "%02d:%02d".format(local.hour, local.minute)
    } catch (_: Exception) {
        ""
    }
}