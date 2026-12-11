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
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.im.demo.IMViewModel
import kotlinx.coroutines.delay

// 通话页：呼出 / 来电 / 通话中 / 结束四态 UI；信令走 av.*，媒体为 mock Token 占位。
@Composable
fun CallScreen(vm: IMViewModel, onBack: () -> Unit) {
    val call by vm.call.collectAsState()
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }

    // 通话计时
    LaunchedEffect(call.phase) {
        while (call.phase == "in_call") {
            delay(1000)
            now = System.currentTimeMillis()
        }
    }

    // 通话被对端终结时提示并返回
    LaunchedEffect(call.phase, call.reason) {
        if (call.phase == "idle" && call.reason.isNotEmpty()) {
            vm.clearCallReason()
            kotlinx.coroutines.delay(1200)
            onBack()
        }
    }

    Column(
        Modifier
            .fillMaxSize()
            .background(Color(0xFF14181F))
            .padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center
    ) {
        Avatar(initialOf(call.peer), Modifier.size(88.dp))
        Spacer(Modifier.height(16.dp))
        Text(call.peer, color = Color.White, style = MaterialTheme.typography.headlineSmall)

        when (call.phase) {
            "outgoing" -> Text(
                "正在等待对方接听（${if (call.mediaType == "audio") "语音" else "视频"}通话）…",
                color = Color(0xFF8A94A6), style = MaterialTheme.typography.bodyMedium
            )

            "incoming" -> Text(
                "邀请你进行${if (call.mediaType == "audio") "语音" else "视频"}通话…",
                color = Color(0xFF8A94A6), style = MaterialTheme.typography.bodyMedium
            )

            "in_call" -> {
                Text(
                    formatDuration(now - call.startedAt),
                    color = Color.White,
                    style = MaterialTheme.typography.displaySmall
                )
                Text(
                    "通话中（${if (call.mediaType == "audio") "语音" else "视频"}）",
                    color = Color(0xFF8A94A6), style = MaterialTheme.typography.bodyMedium
                )
            }

            else -> Text("通话已结束", color = Color(0xFF8A94A6), style = MaterialTheme.typography.bodyMedium)
        }

        Spacer(Modifier.height(20.dp))
        Box(
            Modifier
                .fillMaxWidth()
                .height(200.dp)
                .border(1.dp, Color(0xFF374151), RoundedCornerShape(10.dp))
                .background(Color(0xFF1D242F), RoundedCornerShape(10.dp))
                .padding(24.dp),
            contentAlignment = Alignment.Center
        ) {
            Text(
                "信令演示环境：媒体房 Token 为服务端 mock（room_id: ${call.roomId.ifEmpty { "—" }}）。\n接入真实 RTC 后，此处渲染本地/远端画面，并用该 Token 进房。",
                color = Color(0xFF6B7280),
                style = MaterialTheme.typography.bodySmall,
                textAlign = TextAlign.Center
            )
        }
        Spacer(Modifier.height(36.dp))

        Row(horizontalArrangement = Arrangement.spacedBy(48.dp)) {
            when (call.phase) {
                "outgoing" -> CircleAction("✕", "取消", Color(0xFFD54941)) {
                    vm.cancelCall()
                    onBack()
                }

                "incoming" -> {
                    CircleAction("✕", "拒绝", Color(0xFFD54941)) {
                        vm.rejectCall()
                        onBack()
                    }
                    CircleAction("✓", "接听", Color(0xFF2BA471)) {
                        vm.acceptCall()
                    }
                }

                "in_call" -> CircleAction("✕", "挂断", Color(0xFFD54941)) {
                    vm.hangupCall()
                    onBack()
                }

                else -> Button(onClick = onBack) { Text("返回") }
            }
        }

        Spacer(Modifier.height(24.dp))
        Text(
            "call_id: ${call.callId.ifEmpty { "—" }} · token: ${call.token.ifEmpty { "—" }}",
            color = Color(0xFF4B5563),
            style = MaterialTheme.typography.labelSmall,
            maxLines = 1,
            modifier = Modifier.widthIn(max = 560.dp)
        )
    }
}

@Composable
private fun CircleAction(symbol: String, label: String, color: Color, onClick: () -> Unit) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Button(
            onClick = onClick,
            shape = CircleShape,
            colors = ButtonDefaults.buttonColors(containerColor = color),
            modifier = Modifier.size(64.dp)
        ) { Text(symbol, style = MaterialTheme.typography.titleLarge) }
        Spacer(Modifier.height(6.dp))
        Text(label, color = Color(0xFF8A94A6), style = MaterialTheme.typography.labelSmall)
    }
}

private fun formatDuration(ms: Long): String {
    val total = (ms / 1000).coerceAtLeast(0)
    val h = total / 3600
    val m = (total % 3600) / 60
    val s = total % 60
    return if (h > 0) "%02d:%02d:%02d".format(h, m, s) else "%02d:%02d".format(m, s)
}
