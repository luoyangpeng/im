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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Chat
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Contacts
import androidx.compose.material.icons.filled.Person
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.im.demo.IMViewModel
import com.im.demo.ui.components.ImAvatar
import com.im.demo.ui.components.ImHeaderIconButton
import com.im.demo.ui.components.ImListHeader
import com.im.demo.ui.components.ImSearchRow
import com.im.demo.ui.components.ImUnreadBadge
import com.im.demo.ui.components.formatTime
import com.im.demo.ui.components.msgPreview
import com.im.demo.ui.theme.ImColors
import org.json.JSONObject

// 主界面：底部导航（会话 / 通讯录），对标腾讯 IM 移动端 Tab 结构。
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HomeScreen(vm: IMViewModel, onOpenChat: (String) -> Unit, onLogout: () -> Unit) {
    var tab by remember { mutableIntStateOf(0) }
    val unreadTotal by vm.unreadTotal.collectAsState()
    val applications by vm.applications.collectAsState()
    val userId by vm.userId.collectAsState()

    Scaffold(
        containerColor = Color.White,
        bottomBar = {
            NavigationBar(
                containerColor = Color.White,
                tonalElevation = 0.dp,
            ) {
                NavigationBarItem(
                    selected = tab == 0,
                    onClick = { tab = 0 },
                    icon = {
                        BadgedBox(
                            badge = {
                                if (unreadTotal > 0) {
                                    ImUnreadBadge(unreadTotal)
                                }
                            }
                        ) {
                            Icon(Icons.AutoMirrored.Filled.Chat, contentDescription = "会话")
                        }
                    },
                    label = { Text("会话") },
                    colors = NavigationBarItemDefaults.colors(
                        selectedIconColor = ImColors.Primary,
                        selectedTextColor = ImColors.Primary,
                        indicatorColor = ImColors.PrimarySoft,
                    ),
                )
                NavigationBarItem(
                    selected = tab == 1,
                    onClick = { tab = 1 },
                    icon = {
                        BadgedBox(
                            badge = {
                                if (applications.isNotEmpty()) {
                                    ImUnreadBadge(applications.size)
                                }
                            }
                        ) {
                            Icon(Icons.Default.Contacts, contentDescription = "通讯录")
                        }
                    },
                    label = { Text("通讯录") },
                    colors = NavigationBarItemDefaults.colors(
                        selectedIconColor = ImColors.Primary,
                        selectedTextColor = ImColors.Primary,
                        indicatorColor = ImColors.PrimarySoft,
                    ),
                )
            }
        }
    ) { padding ->
        Column(
            Modifier
                .padding(padding)
                .fillMaxSize()
                .background(Color.White),
        ) {
            ImListHeader(
                title = if (tab == 0) "消息" else "联系人",
                trailing = {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            userId,
                            fontSize = 12.sp,
                            color = ImColors.TextTertiary,
                        )
                        TextButton(onClick = {
                            vm.logout()
                            onLogout()
                        }) {
                            Text("退出", fontSize = 13.sp, color = ImColors.TextSecondary)
                        }
                    }
                },
            )
            HorizontalDivider(color = ImColors.Stroke, thickness = 0.5.dp)
            when (tab) {
                0 -> ConversationScreen(vm, onOpenChat)
                else -> ContactScreen(vm, onOpenChat)
            }
        }
    }
}

// 会话列表：搜索 + 发起会话；未读角标与空态。
@Composable
fun ConversationScreen(vm: IMViewModel, onOpenChat: (String) -> Unit) {
    val conversations by vm.conversations.collectAsState()
    val friends by vm.friends.collectAsState()
    val userId by vm.userId.collectAsState()
    var keyword by remember { mutableStateOf("") }
    var createOpen by remember { mutableStateOf(false) }
    var newPeer by remember { mutableStateOf("") }

    val filtered = remember(conversations, keyword) {
        val kw = keyword.trim().lowercase()
        if (kw.isEmpty()) conversations
        else conversations.filter { c ->
            val peer = c.optString("peer_id").lowercase()
            peer.contains(kw)
        }
    }

    Column(Modifier.fillMaxSize()) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            ImSearchRow(
                value = keyword,
                onValueChange = { keyword = it },
                placeholder = "搜索会话",
                modifier = Modifier.weight(1f),
            )
            Spacer(Modifier.width(10.dp))
            ImHeaderIconButton(onClick = { createOpen = true }) {
                Icon(Icons.Default.Add, contentDescription = "发起会话", tint = ImColors.TextPrimary)
            }
        }

        if (filtered.isEmpty()) {
            ConversationEmptyState(hasSearch = keyword.isNotBlank(), onCreate = { createOpen = true })
        } else {
            LazyColumn(Modifier.fillMaxSize()) {
                items(filtered, key = { it.optString("conv_id") }) { conv ->
                    ConversationRow(conv, onClick = { onOpenChat(conv.optString("peer_id")) })
                    HorizontalDivider(
                        modifier = Modifier.padding(start = 68.dp),
                        color = ImColors.Stroke,
                        thickness = 0.5.dp,
                    )
                }
            }
        }
    }

    if (createOpen) {
        AlertDialog(
            onDismissRequest = { createOpen = false },
            title = { Text("发起会话") },
            text = {
                Column {
                    OutlinedTextField(
                        newPeer,
                        { newPeer = it },
                        placeholder = { Text("输入对方 UserID，如 u_b") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                    )
                    if (friends.isNotEmpty()) {
                        Spacer(Modifier.height(12.dp))
                        Text("从好友中选择", fontSize = 12.sp, color = ImColors.TextTertiary)
                        friends.take(8).forEach { f ->
                            val peer = f.optString("peer_id")
                            Row(
                                Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        newPeer = peer
                                    }
                                    .padding(vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                ImAvatar(peer, size = 32.dp)
                                Spacer(Modifier.width(10.dp))
                                Text(peer)
                            }
                        }
                    }
                }
            },
            confirmButton = {
                Button(
                    onClick = {
                        val peer = newPeer.trim()
                        if (peer.isNotEmpty() && peer != userId) {
                            newPeer = ""
                            createOpen = false
                            onOpenChat(peer)
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = ImColors.Primary),
                ) { Text("开始聊天") }
            },
            dismissButton = {
                TextButton(onClick = { createOpen = false }) { Text("取消") }
            },
        )
    }
}

@Composable
private fun ConversationEmptyState(hasSearch: Boolean, onCreate: () -> Unit) {
    Column(
        Modifier
            .fillMaxSize()
            .padding(32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Text("💬", fontSize = 48.sp)
        Spacer(Modifier.height(12.dp))
        Text(
            if (hasSearch) "没有匹配的会话" else "暂无会话",
            fontSize = 16.sp,
            fontWeight = FontWeight.Medium,
            color = ImColors.TextSecondary,
        )
        if (!hasSearch) {
            Text(
                "点击右上角 + 发起第一个会话",
                fontSize = 13.sp,
                color = ImColors.TextTertiary,
                modifier = Modifier.padding(top = 6.dp),
            )
            Spacer(Modifier.height(16.dp))
            TextButton(onClick = onCreate) {
                Text("发起会话", color = ImColors.Primary)
            }
        }
    }
}

@Composable
private fun ConversationRow(conv: JSONObject, onClick: () -> Unit) {
    val peer = conv.optString("peer_id")
    val summary = conv.optJSONObject("last_msg_summary")
    val unread = conv.optInt("unread")
    val pinned = conv.optBoolean("pinned")

    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .background(if (pinned) ImColors.BgFunction.copy(alpha = 0.5f) else Color.White)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        ImAvatar(peer, size = 44.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                Text(
                    peer,
                    fontWeight = FontWeight.Medium,
                    fontSize = 16.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    formatTime(conv.optString("last_time").ifEmpty { conv.optString("updated_at") }),
                    fontSize = 12.sp,
                    color = ImColors.TextTertiary,
                )
            }
            Spacer(Modifier.height(4.dp))
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(
                    (if (pinned) "[置顶] " else "") + msgPreview(summary),
                    fontSize = 13.sp,
                    color = ImColors.TextSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (unread > 0) {
                    Spacer(Modifier.width(8.dp))
                    ImUnreadBadge(unread, muted = conv.optBoolean("muted"))
                }
            }
        }
    }
}

// 通讯录：新的好友、好友列表、添加好友弹层。
@Composable
fun ContactScreen(vm: IMViewModel, onOpenChat: (String) -> Unit) {
    val friends by vm.friends.collectAsState()
    val applications by vm.applications.collectAsState()
    var addOpen by remember { mutableStateOf(false) }
    var appsExpanded by remember { mutableStateOf(false) }
    var toUserId by remember { mutableStateOf("") }
    var message by remember { mutableStateOf("") }

    LazyColumn(Modifier.fillMaxSize()) {
        item {
            Row(
                Modifier
                    .fillMaxWidth()
                    .clickable { appsExpanded = !appsExpanded }
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    modifier = Modifier
                        .size(44.dp)
                        .background(ImColors.PrimarySoft, RoundedCornerShape(8.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(Icons.Default.Person, contentDescription = null, tint = ImColors.Primary)
                }
                Spacer(Modifier.width(12.dp))
                Text("新的好友", fontSize = 16.sp, modifier = Modifier.weight(1f))
                if (applications.isNotEmpty()) {
                    ImUnreadBadge(applications.size)
                    Spacer(Modifier.width(8.dp))
                }
                Text(
                    if (appsExpanded) "收起" else "查看",
                    fontSize = 13.sp,
                    color = ImColors.TextTertiary,
                )
            }
            HorizontalDivider(modifier = Modifier.padding(start = 68.dp), color = ImColors.Stroke, thickness = 0.5.dp)
        }

        if (appsExpanded && applications.isNotEmpty()) {
            items(applications, key = { it.optString("request_id") }) { app ->
                FriendApplicationRow(app, vm)
                HorizontalDivider(modifier = Modifier.padding(start = 68.dp), color = ImColors.Stroke, thickness = 0.5.dp)
            }
        }

        item {
            Row(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("好友 · ${friends.size}", fontSize = 12.sp, color = ImColors.TextTertiary)
                ImHeaderIconButton(onClick = { addOpen = true }) {
                    Icon(Icons.Default.Add, contentDescription = "添加好友", tint = ImColors.TextPrimary)
                }
            }
        }

        if (friends.isEmpty()) {
            item {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .padding(32.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("暂无好友", color = ImColors.TextSecondary)
                        TextButton(onClick = { addOpen = true }) {
                            Text("添加好友", color = ImColors.Primary)
                        }
                    }
                }
            }
        } else {
            items(friends, key = { it.optString("peer_id") }) { f ->
                val peer = f.optString("peer_id")
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clickable { onOpenChat(peer) }
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    ImAvatar(peer, size = 44.dp)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(peer, fontWeight = FontWeight.Medium, fontSize = 16.sp)
                        Text(peer, fontSize = 12.sp, color = ImColors.TextTertiary)
                    }
                    TextButton(onClick = { vm.removeFriend(peer) }) {
                        Text("删除", fontSize = 13.sp, color = ImColors.TextTertiary)
                    }
                }
                HorizontalDivider(modifier = Modifier.padding(start = 68.dp), color = ImColors.Stroke, thickness = 0.5.dp)
            }
        }
    }

    if (addOpen) {
        AlertDialog(
            onDismissRequest = { addOpen = false },
            title = { Text("添加好友") },
            text = {
                Column {
                    OutlinedTextField(
                        toUserId,
                        { toUserId = it },
                        label = { Text("UserID") },
                        placeholder = { Text("如 u_b") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                    )
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(
                        message,
                        { message = it },
                        label = { Text("验证信息") },
                        placeholder = { Text("我是…") },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                    )
                }
            },
            confirmButton = {
                Button(
                    onClick = {
                        if (toUserId.isNotBlank()) {
                            vm.addFriend(toUserId.trim(), message.trim())
                            toUserId = ""
                            message = ""
                            addOpen = false
                        }
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = ImColors.Primary),
                ) { Text("发送申请") }
            },
            dismissButton = {
                TextButton(onClick = { addOpen = false }) { Text("取消") }
            },
        )
    }
}

@Composable
private fun FriendApplicationRow(app: JSONObject, vm: IMViewModel) {
    val from = app.optString("from_id")
    Row(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        ImAvatar(from, size = 40.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(from, fontWeight = FontWeight.Medium)
            Text(
                app.optString("message").ifEmpty { "请求加你为好友" },
                fontSize = 13.sp,
                color = ImColors.TextSecondary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        TextButton(onClick = { vm.respondFriend(app.optString("request_id"), "accept") }) {
            Text("同意", color = ImColors.Primary)
        }
        TextButton(onClick = { vm.respondFriend(app.optString("request_id"), "reject") }) {
            Text("拒绝", color = ImColors.TextTertiary)
        }
    }
}