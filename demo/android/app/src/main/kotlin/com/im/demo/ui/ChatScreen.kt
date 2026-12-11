package com.im.demo.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import coil.compose.AsyncImage
import com.im.demo.IMViewModel
import org.json.JSONObject

// 聊天页：漫游加载、文本/图片发送、长按撤回、已读回执、音视频呼叫入口。
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChatScreen(vm: IMViewModel, peer: String, onBack: () -> Unit, onCall: () -> Unit) {
    val messagesMap by vm.messages.collectAsState()
    val peerReadSeq by vm.peerReadSeq.collectAsState()
    val roamDone by vm.roamDone.collectAsState()
    val userId by vm.userId.collectAsState()
    val list = messagesMap[peer] ?: emptyList()
    val listState = rememberLazyListState()
    val ctx = LocalContext.current
    var draft by remember { mutableStateOf("") }

    val pickImage = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri != null) {
            val bytes = ctx.contentResolver.openInputStream(uri)?.use { it.readBytes() }
            if (bytes != null) {
                val mime = ctx.contentResolver.getType(uri) ?: "image/jpeg"
                vm.sendImage(peer, "image_${System.currentTimeMillis()}.jpg", mime, bytes)
            }
        }
    }

    LaunchedEffect(peer) {
        vm.activePeer = peer
        if ((vm.messages.value[peer] ?: emptyList()).isEmpty()) {
            vm.loadRoam(peer)
        }
        vm.markRead(peer)
    }
    androidx.compose.runtime.DisposableEffect(Unit) {
        onDispose { vm.activePeer = "" }
    }

    // 新消息到达时滚动到底部并即时上报已读
    LaunchedEffect(list.size) {
        if (list.isNotEmpty()) {
            listState.animateScrollToItem(list.size - 1)
            vm.markRead(peer)
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(peer) },
                navigationIcon = {
                    TextButton(onClick = onBack) { Text("‹ 返回") }
                },
                actions = {
                    IconButton(onClick = {
                        vm.startCall(peer, "audio")
                        onCall()
                    }) { Text("📞") }
                    IconButton(onClick = {
                        vm.startCall(peer, "video")
                        onCall()
                    }) { Text("📹") }
                }
            )
        }
    ) { padding ->
        Column(
            Modifier
                .padding(padding)
                .fillMaxSize()
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                if (roamDone[peer] != true) {
                    item {
                        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                            TextButton(onClick = {
                                val first = list.firstOrNull()
                                vm.loadRoam(peer, first?.optLong("msg_seq") ?: 0L)
                            }) { Text("加载更多历史消息") }
                        }
                    }
                }
                items(list, key = { it.optString("msg_id") }) { msg ->
                    MessageRow(
                        msg = msg,
                        isSelf = msg.optString("from_id") == userId,
                        readLabel = run {
                            val lastSelf = list.lastOrNull { it.optString("from_id") == userId && it.optString("status") != "revoked" }
                            if (lastSelf != null && lastSelf.optString("msg_id") == msg.optString("msg_id")) {
                                if (msg.optLong("msg_seq") <= (peerReadSeq[peer] ?: 0L)) "已读" else "未读"
                            } else ""
                        },
                        onRevoke = { vm.revoke(msg.optString("msg_id")) }
                    )
                }
            }

            Row(
                Modifier
                    .fillMaxWidth()
                    .background(Color.White)
                    .padding(10.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                IconButton(onClick = { pickImage.launch("image/*") }) { Text("🖼") }
                OutlinedTextField(
                    draft, { draft = it },
                    placeholder = { Text("输入消息") },
                    modifier = Modifier.weight(1f),
                    maxLines = 3
                )
                Spacer(Modifier.width(8.dp))
                Button(
                    onClick = {
                        val text = draft.trim()
                        if (text.isNotEmpty()) {
                            vm.sendText(peer, text)
                            draft = ""
                        }
                    },
                    enabled = draft.isNotBlank()
                ) { Text("发送") }
            }
        }
    }
}

@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
private fun MessageRow(msg: JSONObject, isSelf: Boolean, readLabel: String, onRevoke: () -> Unit) {
    var menuOpen by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = if (isSelf) Arrangement.End else Arrangement.Start
    ) {
        if (!isSelf) {
            Avatar(initialOf(msg.optString("from_id")), Modifier.size(34.dp))
            Spacer(Modifier.width(8.dp))
        }
        Column(horizontalAlignment = if (isSelf) Alignment.End else Alignment.Start) {
            Box {
                val revoked = msg.optString("status") == "revoked"
                val bubbleColor = when {
                    revoked -> Color(0xFFF0F2F5)
                    isSelf -> Color(0xFF95EC69)
                    else -> Color.White
                }
                Column(
                    Modifier
                        .widthIn(max = 260.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .background(bubbleColor)
                        .combinedClickable(
                            onClick = {},
                            onLongClick = { if (isSelf && !revoked) menuOpen = true }
                        )
                        .padding(horizontal = 10.dp, vertical = 8.dp)
                ) {
                    when {
                        revoked -> Text("消息已撤回", style = MaterialTheme.typography.bodySmall, color = Color.Gray)
                        msg.optInt("msg_type") == 2 -> {
                            val url = msg.optJSONObject("content")?.optString("url").orEmpty()
                            AsyncImage(
                                model = url,
                                contentDescription = "图片消息",
                                modifier = Modifier
                                    .widthIn(max = 220.dp)
                                    .clip(RoundedCornerShape(6.dp)),
                                contentScale = ContentScale.FillWidth
                            )
                        }

                        else -> Text(msg.optJSONObject("content")?.optString("text").orEmpty())
                    }
                }
                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                    DropdownMenuItem(text = { Text("撤回") }, onClick = {
                        menuOpen = false
                        onRevoke()
                    })
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(formatTime(msg.optString("created_at")), style = MaterialTheme.typography.labelSmall, color = Color.Gray)
                if (readLabel.isNotEmpty()) {
                    Spacer(Modifier.width(6.dp))
                    Text(readLabel, style = MaterialTheme.typography.labelSmall, color = Color.Gray)
                }
            }
        }
        if (isSelf) {
            Spacer(Modifier.width(8.dp))
            Avatar(initialOf(msg.optString("from_id")), Modifier.size(34.dp))
        }
    }
}