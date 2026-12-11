package com.im.demo.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Badge
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.im.demo.IMViewModel
import org.json.JSONObject

// 主界面：底部导航（会话 / 通讯录），右上角退出登录。
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(vm: IMViewModel, onOpenChat: (String) -> Unit, onLogout: () -> Unit) {
    var tab by remember { mutableIntStateOf(0) }
    val unreadTotal by vm.unreadTotal.collectAsState()
    val applications by vm.applications.collectAsState()
    val userId by vm.userId.collectAsState()

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(if (tab == 0) "会话" else "通讯录") },
                actions = {
                    Text(userId, style = MaterialTheme.typography.bodySmall)
                    TextButton(onClick = {
                        vm.logout()
                        onLogout()
                    }) { Text("退出") }
                }
            )
        },
        bottomBar = {
            NavigationBar {
                NavigationBarItem(
                    selected = tab == 0,
                    onClick = { tab = 0 },
                    icon = {
                        Box {
                            Text("💬")
                            if (unreadTotal > 0) {
                                Badge(modifier = Modifier.align(Alignment.TopEnd)) {
                                    Text(if (unreadTotal > 99) "99+" else unreadTotal.toString())
                                }
                            }
                        }
                    },
                    label = { Text("会话") }
                )
                NavigationBarItem(
                    selected = tab == 1,
                    onClick = { tab = 1 },
                    icon = {
                        Box {
                            Text("👥")
                            if (applications.isNotEmpty()) {
                                Badge(modifier = Modifier.align(Alignment.TopEnd)) {
                                    Text(applications.size.toString())
                                }
                            }
                        }
                    },
                    label = { Text("通讯录") }
                )
            }
        }
    ) { padding ->
        Box(Modifier.padding(padding)) {
            if (tab == 0) {
                ConversationScreen(vm, onOpenChat)
            } else {
                ContactScreen(vm, onOpenChat)
            }
        }
    }
}

// 会话列表页：顶部输入 UserID 发起会话，列表实时刷新未读角标。
@Composable
fun ConversationScreen(vm: IMViewModel, onOpenChat: (String) -> Unit) {
    val conversations by vm.conversations.collectAsState()
    var newPeer by remember { mutableStateOf("") }

    Column(Modifier.fillMaxSize()) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            OutlinedTextField(
                newPeer, { newPeer = it },
                placeholder = { Text("输入对方 UserID 发起会话，如 u_b") },
                modifier = Modifier.weight(1f),
                singleLine = true
            )
            Spacer(Modifier.width(8.dp))
            Button(onClick = {
                val peer = newPeer.trim()
                if (peer.isNotEmpty() && peer != vm.userId.value) {
                    newPeer = ""
                    onOpenChat(peer)
                }
            }) { Text("发起") }
        }

        if (conversations.isEmpty()) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Text("暂无会话", color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        LazyColumn {
            items(conversations, key = { it.optString("conv_id") }) { conv ->
                ConversationRow(conv, onClick = { onOpenChat(conv.optString("peer_id")) })
            }
        }
    }
}

@Composable
private fun ConversationRow(conv: JSONObject, onClick: () -> Unit) {
    val peer = conv.optString("peer_id")
    val summary = conv.optJSONObject("last_msg_summary")
    val unread = conv.optInt("unread")
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Avatar(initialOf(peer), Modifier.size(44.dp))
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(peer, style = MaterialTheme.typography.bodyLarge)
                Text(formatTime(conv.optString("last_time").ifEmpty { conv.optString("updated_at") }), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(
                    (if (conv.optBoolean("pinned")) "[置顶] " else "") + msgPreview(summary),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1
                )
                if (unread > 0) {
                    Badge { Text(if (unread > 99) "99+" else unread.toString()) }
                }
            }
        }
    }
}

// 通讯录页：添加好友、申请列表、好友列表。
@Composable
fun ContactScreen(vm: IMViewModel, onOpenChat: (String) -> Unit) {
    val friends by vm.friends.collectAsState()
    val applications by vm.applications.collectAsState()
    var toUserId by remember { mutableStateOf("") }
    var message by remember { mutableStateOf("") }

    LazyColumn(
        Modifier
            .fillMaxSize()
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        item {
            Card(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp)) {
                    Text("添加好友", style = MaterialTheme.typography.titleSmall)
                    OutlinedTextField(toUserId, { toUserId = it }, placeholder = { Text("对方 UserID，如 u_b") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
                    OutlinedTextField(message, { message = it }, placeholder = { Text("验证信息（可选）") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
                    Button(
                        onClick = {
                            if (toUserId.isNotBlank()) {
                                vm.addFriend(toUserId.trim(), message.trim())
                                toUserId = ""
                                message = ""
                            }
                        },
                        modifier = Modifier.align(Alignment.End)
                    ) { Text("发送申请") }
                }
            }
        }

        if (applications.isNotEmpty()) {
            item {
                Card(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp)) {
                        Text("好友申请（${applications.size}）", style = MaterialTheme.typography.titleSmall)
                        applications.forEach { app ->
                            Row(
                                Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Avatar(initialOf(app.optString("from_id")), Modifier.size(36.dp))
                                Spacer(Modifier.width(10.dp))
                                Column(Modifier.weight(1f)) {
                                    Text(app.optString("from_id"))
                                    Text(app.optString("message").ifEmpty { "请求加你为好友" }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                TextButton(onClick = { vm.respondFriend(app.optString("request_id"), "accept") }) { Text("同意") }
                                TextButton(onClick = { vm.respondFriend(app.optString("request_id"), "reject") }) { Text("拒绝") }
                            }
                        }
                    }
                }
            }
        }

        item {
            Card(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp)) {
                    Text("好友列表（${friends.size}）", style = MaterialTheme.typography.titleSmall)
                    if (friends.isEmpty()) {
                        Text("暂无好友", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    friends.forEach { f ->
                        val peer = f.optString("peer_id")
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .padding(vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Avatar(initialOf(peer), Modifier.size(36.dp))
                            Spacer(Modifier.width(10.dp))
                            Text(peer, Modifier.weight(1f))
                            TextButton(onClick = { onOpenChat(peer) }) { Text("发消息") }
                            TextButton(onClick = { vm.removeFriend(peer) }) { Text("删除") }
                        }
                    }
                }
            }
        }
    }
}

// ---------- 通用小组件与格式化 ----------

@Composable
fun Avatar(initial: String, modifier: Modifier = Modifier) {
    Box(
        modifier = modifier.background(
            color = MaterialTheme.colorScheme.primary,
            shape = androidx.compose.foundation.shape.RoundedCornerShape(6.dp)
        ),
        contentAlignment = Alignment.Center
    ) {
        Text(initial, color = MaterialTheme.colorScheme.onPrimary, style = MaterialTheme.typography.titleMedium)
    }
}

fun initialOf(id: String): String =
    id.removePrefix("u_").firstOrNull()?.uppercaseChar()?.toString() ?: "?"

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

// formatTime 解析服务端 UTC 时间（RFC3339 或 DATETIME 格式），按本地时区展示。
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
