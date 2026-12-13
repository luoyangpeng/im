package com.im.demo.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Image
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Phone
import androidx.compose.material.icons.filled.Videocam
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.im.demo.IMViewModel
import com.im.demo.ui.components.ImAvatar
import com.im.demo.ui.components.formatMsgTime
import com.im.demo.ui.theme.ImColors
import org.json.JSONObject

// 聊天页：顶栏通话入口、气泡区、底部工具栏（图片/通话）。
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
    DisposableEffect(Unit) {
        onDispose { vm.activePeer = "" }
    }

    LaunchedEffect(list.size) {
        if (list.isNotEmpty()) {
            listState.animateScrollToItem(list.size - 1)
            vm.markRead(peer)
        }
    }

    Scaffold(
        containerColor = ImColors.BgChat,
        topBar = {
            TopAppBar(
                title = {
                    Text(peer, fontWeight = FontWeight.SemiBold, fontSize = 17.sp)
                },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回")
                    }
                },
                actions = {
                    IconButton(onClick = {
                        vm.startCall(peer, "audio")
                        onCall()
                    }) {
                        Icon(Icons.Default.Phone, contentDescription = "语音通话", tint = ImColors.TextPrimary)
                    }
                    IconButton(onClick = {
                        vm.startCall(peer, "video")
                        onCall()
                    }) {
                        Icon(Icons.Default.Videocam, contentDescription = "视频通话", tint = ImColors.TextPrimary)
                    }
                    IconButton(onClick = { }) {
                        Icon(Icons.Default.MoreVert, contentDescription = "更多", tint = ImColors.TextPrimary)
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = Color.White,
                    titleContentColor = ImColors.TextPrimary,
                ),
            )
        },
    ) { padding ->
        Column(
            Modifier
                .padding(padding)
                .fillMaxSize()
                .imePadding(),
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .background(ImColors.BgChat)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (roamDone[peer] != true) {
                    item {
                        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                            TextButton(onClick = {
                                val first = list.firstOrNull()
                                vm.loadRoam(peer, first?.optLong("msg_seq") ?: 0L)
                            }) {
                                Text("加载更多历史消息", color = ImColors.Primary, fontSize = 13.sp)
                            }
                        }
                    }
                } else if (list.isNotEmpty()) {
                    item {
                        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                            Text("—— 已加载全部 ——", fontSize = 12.sp, color = ImColors.TextTertiary)
                        }
                    }
                }
                items(list, key = { it.optString("msg_id") }) { msg ->
                    MessageRow(
                        msg = msg,
                        isSelf = msg.optString("from_id") == userId,
                        readLabel = run {
                            val lastSelf = list.lastOrNull {
                                it.optString("from_id") == userId && it.optString("status") != "revoked"
                            }
                            if (lastSelf != null && lastSelf.optString("msg_id") == msg.optString("msg_id")) {
                                if (msg.optLong("msg_seq") <= (peerReadSeq[peer] ?: 0L)) "已读" else "未读"
                            } else ""
                        },
                        onRevoke = { vm.revoke(msg.optString("msg_id")) },
                    )
                }
            }

            ChatInputBar(
                draft = draft,
                onDraftChange = { draft = it },
                onPickImage = { pickImage.launch("image/*") },
                onCallAudio = {
                    vm.startCall(peer, "audio")
                    onCall()
                },
                onCallVideo = {
                    vm.startCall(peer, "video")
                    onCall()
                },
                onSend = {
                    val text = draft.trim()
                    if (text.isNotEmpty()) {
                        vm.sendText(peer, text)
                        draft = ""
                    }
                },
            )
        }
    }
}

@Composable
private fun ChatInputBar(
    draft: String,
    onDraftChange: (String) -> Unit,
    onPickImage: () -> Unit,
    onCallAudio: () -> Unit,
    onCallVideo: () -> Unit,
    onSend: () -> Unit,
) {
    Column(
        Modifier
            .fillMaxWidth()
            .background(Color.White),
    ) {
        HorizontalDivider(color = ImColors.Stroke, thickness = 0.5.dp)
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 4.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onPickImage, modifier = Modifier.size(40.dp)) {
                Icon(Icons.Default.Image, contentDescription = "图片", tint = ImColors.TextSecondary)
            }
            IconButton(onClick = onCallAudio, modifier = Modifier.size(40.dp)) {
                Icon(Icons.Default.Phone, contentDescription = "语音通话", tint = ImColors.TextSecondary)
            }
            IconButton(onClick = onCallVideo, modifier = Modifier.size(40.dp)) {
                Icon(Icons.Default.Videocam, contentDescription = "视频通话", tint = ImColors.TextSecondary)
            }
        }
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.Bottom,
        ) {
            BasicTextField(
                value = draft,
                onValueChange = onDraftChange,
                textStyle = TextStyle(fontSize = 15.sp, color = ImColors.TextPrimary),
                cursorBrush = SolidColor(ImColors.Primary),
                modifier = Modifier
                    .weight(1f)
                    .height(88.dp)
                    .clip(RoundedCornerShape(6.dp))
                    .background(ImColors.BgFunction)
                    .padding(12.dp),
                decorationBox = { inner ->
                    Box(Modifier.fillMaxSize()) {
                        if (draft.isEmpty()) {
                            Text("输入消息", color = ImColors.TextTertiary, fontSize = 15.sp)
                        }
                        inner()
                    }
                },
            )
            Spacer(Modifier.width(10.dp))
            Button(
                onClick = onSend,
                enabled = draft.isNotBlank(),
                colors = ButtonDefaults.buttonColors(
                    containerColor = ImColors.Primary,
                    disabledContainerColor = ImColors.Primary.copy(alpha = 0.4f),
                ),
                shape = RoundedCornerShape(6.dp),
            ) {
                Text("发送")
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun MessageRow(msg: JSONObject, isSelf: Boolean, readLabel: String, onRevoke: () -> Unit) {
    var menuOpen by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth(),
        horizontalArrangement = if (isSelf) Arrangement.End else Arrangement.Start,
        verticalAlignment = Alignment.Top,
    ) {
        if (!isSelf) {
            ImAvatar(msg.optString("from_id"), size = 36.dp)
            Spacer(Modifier.width(8.dp))
        }
        Column(
            horizontalAlignment = if (isSelf) Alignment.End else Alignment.Start,
            modifier = Modifier.widthIn(max = 280.dp),
        ) {
            Box {
                val revoked = msg.optString("status") == "revoked"
                val bubbleColor = when {
                    revoked -> ImColors.BgFunction
                    isSelf -> ImColors.BubbleSelf
                    else -> ImColors.BubblePeer
                }
                val cornerShape = if (isSelf) {
                    RoundedCornerShape(topStart = 8.dp, topEnd = 2.dp, bottomEnd = 8.dp, bottomStart = 8.dp)
                } else {
                    RoundedCornerShape(topStart = 2.dp, topEnd = 8.dp, bottomEnd = 8.dp, bottomStart = 8.dp)
                }
                Column(
                    Modifier
                        .clip(cornerShape)
                        .background(bubbleColor)
                        .combinedClickable(
                            onClick = {},
                            onLongClick = { if (isSelf && !revoked) menuOpen = true },
                        )
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                ) {
                    when {
                        revoked -> Text("消息已撤回", fontSize = 14.sp, color = ImColors.TextTertiary)
                        msg.optInt("msg_type") == 2 -> {
                            val url = msg.optJSONObject("content")?.optString("url").orEmpty()
                            AsyncImage(
                                model = url,
                                contentDescription = "图片消息",
                                modifier = Modifier
                                    .widthIn(max = 220.dp)
                                    .clip(RoundedCornerShape(4.dp)),
                                contentScale = ContentScale.FillWidth,
                            )
                        }

                        else -> Text(
                            msg.optJSONObject("content")?.optString("text").orEmpty(),
                            fontSize = 15.sp,
                            color = ImColors.TextPrimary,
                            lineHeight = 22.sp,
                        )
                    }
                }
                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                    DropdownMenuItem(
                        text = { Text("撤回") },
                        onClick = {
                            menuOpen = false
                            onRevoke()
                        },
                    )
                }
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.padding(top = 4.dp, start = 2.dp, end = 2.dp),
            ) {
                if (readLabel.isNotEmpty()) {
                    Text(readLabel, fontSize = 11.sp, color = ImColors.TextTertiary)
                    Spacer(Modifier.width(6.dp))
                }
                Text(formatMsgTime(msg.optString("created_at")), fontSize = 11.sp, color = ImColors.TextTertiary)
            }
        }
        if (isSelf) {
            Spacer(Modifier.width(8.dp))
            ImAvatar(msg.optString("from_id"), size = 36.dp)
        }
    }
}