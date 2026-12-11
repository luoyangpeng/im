package com.im.demo

import android.net.Uri
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.im.demo.ui.CallScreen
import com.im.demo.ui.ChatScreen
import com.im.demo.ui.HomeScreen
import com.im.demo.ui.LoginScreen

private val DemoColorScheme = lightColorScheme(
    primary = Color(0xFF1F6FEB),
    secondary = Color(0xFF67A0F5),
    background = Color(0xFFF3F5F7)
)

class MainActivity : ComponentActivity() {
    private val vm: IMViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme(colorScheme = DemoColorScheme) {
                Surface(modifier = Modifier.fillMaxSize()) {
                    AppNavHost(vm)
                }
            }
        }
    }
}

@Composable
fun AppNavHost(vm: IMViewModel) {
    val nav = rememberNavController()
    val call by vm.call.collectAsState()
    val event by vm.event.collectAsState()
    val ctx = androidx.compose.ui.platform.LocalContext.current

    // 来电自动跳入全屏通话页
    LaunchedEffect(call.phase) {
        if (call.phase == "incoming") {
            nav.navigateSingleTop("call")
        }
    }

    // 一次性事件（Toast / 被踢回登录页）
    LaunchedEffect(event) {
        val e = event ?: return@LaunchedEffect
        Toast.makeText(ctx, e.message, Toast.LENGTH_SHORT).show()
        vm.consumeEvent()
        if (e.toLogin) {
            nav.navigate("login") { popUpTo(0) { inclusive = true } }
        }
    }

    NavHost(navController = nav, startDestination = "login") {
        composable("login") {
            LoginScreen(vm, onLoggedIn = {
                nav.navigate("home") { popUpTo("login") { inclusive = true } }
            })
        }
        composable("home") {
            HomeScreen(
                vm,
                onOpenChat = { peer -> nav.navigate("chat/${Uri.encode(peer)}") },
                onLogout = { nav.navigate("login") { popUpTo(0) { inclusive = true } } }
            )
        }
        composable("chat/{peer}") { backStackEntry ->
            ChatScreen(
                vm,
                peer = backStackEntry.arguments?.getString("peer").orEmpty(),
                onBack = { nav.popBackStack() },
                onCall = { nav.navigateSingleTop("call") }
            )
        }
        composable("call") {
            CallScreen(vm, onBack = { nav.popBackStack() })
        }
    }
}

// navigateSingleTop 避免来电事件重复压栈多个通话页。
private fun NavHostController.navigateSingleTop(route: String) {
    if (currentDestination?.route != route) {
        navigate(route) { launchSingleTop = true }
    }
}
