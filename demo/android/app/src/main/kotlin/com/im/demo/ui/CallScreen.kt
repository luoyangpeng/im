package com.im.demo.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Call
import androidx.compose.material.icons.filled.CallEnd
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.im.demo.IMViewModel
import com.im.demo.ui.components.ImAvatar
import com.im.demo.ui.theme.ImColors
import kotlinx.coroutines.delay

// 通话页：深色全屏；呼出 / 来电 / 通话中 / 结束四态。
@Composable
fun CallScreen(vm: IMViewModel, onBack: () -> Unit) {
    val call by vm.call.collectAsState()
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }

    LaunchedEffect(call.phase) {
        while (call.phase == "in_call") {
            delay(1000)
            now = System.currentTimeMillis()
        }
    }

    LaunchedEffect(call.phase, call.reason) {
        if (call.phase == "idle" && call.reason.isNotEmpty()) {
            vm.clearCallReason()
            delay(1200)
            onBack()
        }
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(ImColors.CallBg)
            .padding(horizontal = 24.dp, vertical = 32.dp),
    ) {
        Column(
            Modifier
                .fillMaxSize()
                .align(Alignment.Center),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            ImAvatar(call.peer, size = 96.dp, cornerRadius = 48.dp)
            Spacer(Modifier.height(20.dp))
            Text(
                call.peer,
                color = Color.White,
                fontSize = 22.sp,
                fontWeight = FontWeight.Medium,
            )
            Spacer(Modifier.height(8.dp))

            when (call.phase) {
                "outgoing" -> CallStatusText(
                    "正在等待对方接听（${if (call.mediaType == "audio") "语音" else "视频"}通话）…",
                )

                "incoming" -> CallStatusText(
                    "邀请你进行${if (call.mediaType == "audio") "语音" else "视频"}通话…",
                )

                "in_call" -> {
                    Text(
                        formatDuration(now - call.startedAt),
                        color = Color.White,
                        fontSize = 32.sp,
                        fontWeight = FontWeight.Light,
                    )
                    CallStatusText("通话中（${if (call.mediaType == "audio") "语音" else "视频"}）")
                }

                else -> CallStatusText(
                    if (call.reason.isNotEmpty()) call.reason else "通话已结束",
                )
            }

            Spacer(Modifier.height(24.dp))
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(180.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .border(1.dp, Color(0xFF374151), RoundedCornerShape(12.dp))
                    .background(Color(0xFF1D242F))
                    .padding(20.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    "信令演示：媒体 Token 为服务端 mock（room: ${call.roomId.ifEmpty { "—" }}）。\n" +
                        "接入真实 RTC 后在此渲染本地/远端画面。",
                    color = Color(0xFF6B7280),
                    fontSize = 13.sp,
                    textAlign = TextAlign.Center,
                    lineHeight = 20.sp,
                )
            }

            Spacer(Modifier.height(40.dp))

            Row(horizontalArrangement = Arrangement.spacedBy(56.dp)) {
                when (call.phase) {
                    "outgoing" -> CircleCallButton(
                        label = "取消",
                        color = ImColors.Danger,
                        icon = { Icon(Icons.Default.CallEnd, contentDescription = null, tint = Color.White) },
                        onClick = {
                            vm.cancelCall()
                            onBack()
                        },
                    )

                    "incoming" -> {
                        CircleCallButton(
                            label = "拒绝",
                            color = ImColors.Danger,
                            icon = { Icon(Icons.Default.CallEnd, contentDescription = null, tint = Color.White) },
                            onClick = {
                                vm.rejectCall()
                                onBack()
                            },
                        )
                        CircleCallButton(
                            label = "接听",
                            color = ImColors.Success,
                            icon = { Icon(Icons.Default.Call, contentDescription = null, tint = Color.White) },
                            onClick = { vm.acceptCall() },
                        )
                    }

                    "in_call" -> CircleCallButton(
                        label = "挂断",
                        color = ImColors.Danger,
                        icon = { Icon(Icons.Default.CallEnd, contentDescription = null, tint = Color.White) },
                        onClick = {
                            vm.hangupCall()
                            onBack()
                        },
                    )

                    else -> Button(onClick = onBack) { Text("返回") }
                }
            }
        }

        Text(
            "call_id: ${call.callId.ifEmpty { "—" }}",
            color = Color(0xFF4B5563),
            fontSize = 11.sp,
            maxLines = 1,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .widthIn(max = 400.dp),
        )
    }
}

@Composable
private fun CallStatusText(text: String) {
    Text(text, color = Color(0xFF8A94A6), fontSize = 14.sp, textAlign = TextAlign.Center)
}

@Composable
private fun CircleCallButton(
    label: String,
    color: Color,
    icon: @Composable () -> Unit,
    onClick: () -> Unit,
) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Button(
            onClick = onClick,
            shape = CircleShape,
            colors = ButtonDefaults.buttonColors(containerColor = color),
            modifier = Modifier.size(68.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(0.dp),
        ) {
            icon()
        }
        Spacer(Modifier.height(8.dp))
        Text(label, color = Color(0xFF8A94A6), fontSize = 12.sp)
    }
}

private fun formatDuration(ms: Long): String {
    val total = (ms / 1000).coerceAtLeast(0)
    val h = total / 3600
    val m = (total % 3600) / 60
    val s = total % 60
    return if (h > 0) "%02d:%02d:%02d".format(h, m, s) else "%02d:%02d".format(m, s)
}