package com.im.demo.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.im.demo.IMViewModel
import com.im.demo.ui.theme.ImColors
import com.im.sdk.ConnectionState

// 登录页：品牌区 + 表单，默认值对齐 configs/config.yaml，本地签发 UserSig（仅调试）。
@Composable
fun LoginScreen(vm: IMViewModel, onLoggedIn: () -> Unit) {
    var wsUrl by remember { mutableStateOf("ws://10.0.2.2:8080/ws") }
    var sdkAppId by remember { mutableStateOf("10001") }
    var userId by remember { mutableStateOf("u_a") }
    var secret by remember { mutableStateOf("dev_secret_change_me") }
    val connState by vm.connState.collectAsState()

    LaunchedEffect(connState) {
        if (connState == ConnectionState.LOGGED_IN) {
            onLoggedIn()
        }
    }

    Column(Modifier.fillMaxSize()) {
        // 品牌 Hero（对标 TUIKit 登录左侧渐变）
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .weight(0.38f)
                .background(
                    Brush.linearGradient(
                        colors = listOf(ImColors.Primary, Color(0xFF0D3F9C)),
                    )
                )
                .padding(horizontal = 28.dp, vertical = 32.dp),
        ) {
            Column(Modifier.align(Alignment.BottomStart)) {
                Text(
                    "自建 IM",
                    color = Color.White,
                    fontSize = 28.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 0.5.sp,
                )
                Spacer(Modifier.height(10.dp))
                Text(
                    "对标腾讯云 Chat UIKit 体验：会话、单聊、联系人与音视频信令。",
                    color = Color.White.copy(alpha = 0.88f),
                    fontSize = 14.sp,
                    lineHeight = 22.sp,
                )
            }
        }

        // 表单面板（圆角顶盖叠在 Hero 下）
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .weight(0.62f)
                .background(
                    Color.White,
                    RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
                )
                .padding(horizontal = 24.dp, vertical = 28.dp)
                .verticalScroll(rememberScrollState()),
        ) {
            Text("登录", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            Text(
                "本地签发测试 UserSig，仅用于联调",
                style = MaterialTheme.typography.bodySmall,
                color = ImColors.TextSecondary,
                modifier = Modifier.padding(top = 4.dp, bottom = 16.dp),
            )

            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text("快捷账号：", fontSize = 12.sp, color = ImColors.TextSecondary)
                listOf("u_a", "u_b", "u_c").forEach { id ->
                    TextButton(onClick = { userId = id }) {
                        Text(id, color = ImColors.Primary, fontSize = 13.sp)
                    }
                }
            }

            val fieldColors = OutlinedTextFieldDefaults.colors(
                focusedBorderColor = ImColors.Primary,
                cursorColor = ImColors.Primary,
            )
            OutlinedTextField(
                wsUrl,
                { wsUrl = it },
                label = { Text("WS 地址（模拟器 10.0.2.2）") },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                colors = fieldColors,
            )
            Spacer(Modifier.height(10.dp))
            OutlinedTextField(
                sdkAppId,
                { sdkAppId = it },
                label = { Text("SDKAppID") },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                colors = fieldColors,
            )
            Spacer(Modifier.height(10.dp))
            OutlinedTextField(
                userId,
                { userId = it },
                label = { Text("UserID") },
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                colors = fieldColors,
            )
            Spacer(Modifier.height(10.dp))
            OutlinedTextField(
                secret,
                { secret = it },
                label = { Text("测试密钥") },
                visualTransformation = PasswordVisualTransformation(),
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                colors = fieldColors,
            )
            Text(
                "生产环境必须由业务服务端签发 UserSig",
                style = MaterialTheme.typography.bodySmall,
                color = ImColors.Danger,
                modifier = Modifier.padding(top = 8.dp),
            )
            Spacer(Modifier.height(20.dp))
            Button(
                onClick = { vm.login(wsUrl.trim(), sdkAppId.trim(), userId.trim(), secret.trim()) },
                enabled = connState != ConnectionState.CONNECTING,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
                shape = RoundedCornerShape(8.dp),
                colors = ButtonDefaults.buttonColors(containerColor = ImColors.Primary),
            ) {
                Text(if (connState == ConnectionState.CONNECTING) "登录中…" else "登录")
            }
        }
    }
}