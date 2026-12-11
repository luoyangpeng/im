package com.im.demo.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.im.demo.IMViewModel
import com.im.sdk.ConnectionState

// 登录页：默认值对齐 configs/config.yaml 开发配置，本地签发 UserSig（仅调试）。
@Composable
fun LoginScreen(vm: IMViewModel, onLoggedIn: () -> Unit) {
    var wsUrl by remember { mutableStateOf("ws://10.0.2.2:8080/ws") }
    var sdkAppId by remember { mutableStateOf("10001") }
    var userId by remember { mutableStateOf("u_a") }
    var secret by remember { mutableStateOf("dev_secret_change_me") }
    val connState by vm.connState.collectAsState()

    // 登录成功后跳转主界面
    androidx.compose.runtime.LaunchedEffect(connState) {
        if (connState == ConnectionState.LOGGED_IN) {
            onLoggedIn()
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(24.dp),
        verticalArrangement = Arrangement.Center
    ) {
        Text("自建 IM Android Demo", style = MaterialTheme.typography.headlineSmall)
        Text(
            "快速跑通单聊 / 会话 / 好友 / 音视频信令",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant
        )
        Spacer(Modifier.height(8.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("快捷账号：", style = MaterialTheme.typography.bodySmall)
            listOf("u_a", "u_b", "u_c").forEach { id ->
                TextButton(onClick = { userId = id }) { Text(id) }
            }
        }
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(wsUrl, { wsUrl = it }, label = { Text("WS 地址（模拟器用 10.0.2.2）") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(sdkAppId, { sdkAppId = it }, label = { Text("SDKAppID") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(userId, { userId = it }, label = { Text("UserID") }, modifier = Modifier.fillMaxWidth(), singleLine = true)
        Spacer(Modifier.height(8.dp))
        OutlinedTextField(
            secret, { secret = it },
            label = { Text("测试密钥") },
            visualTransformation = PasswordVisualTransformation(),
            modifier = Modifier.fillMaxWidth(),
            singleLine = true
        )
        Spacer(Modifier.height(8.dp))
        Text(
            "测试密钥仅用于本地调试签发 UserSig，生产环境必须由业务服务端签发",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.error
        )
        Spacer(Modifier.height(16.dp))
        Button(
            onClick = { vm.login(wsUrl.trim(), sdkAppId.trim(), userId.trim(), secret.trim()) },
            enabled = connState != ConnectionState.CONNECTING,
            modifier = Modifier.fillMaxWidth()
        ) {
            Text(if (connState == ConnectionState.CONNECTING) "登录中…" else "登录")
        }
        Spacer(Modifier.width(8.dp))
    }
}
