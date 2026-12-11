<template>
  <el-container class="main-layout">
    <el-aside width="220px" class="main-aside">
      <div class="main-logo">自建 IM Demo</div>
      <el-menu class="main-menu" :default-active="activeMenu" background-color="#20293a" text-color="#c0c8d4" active-text-color="#ffffff" router>
        <el-menu-item index="/conversations">
          <el-icon><ChatDotRound /></el-icon>
          <span>会话</span>
          <el-badge v-if="store.unreadTotal > 0" :value="store.unreadTotal" :max="99" style="margin-left: 8px" />
        </el-menu-item>
        <el-menu-item index="/contacts">
          <el-icon><User /></el-icon>
          <span>通讯录</span>
          <el-badge v-if="store.applications.length > 0" :value="store.applications.length" :max="99" style="margin-left: 8px" />
        </el-menu-item>
      </el-menu>
      <div class="main-user">
        <span>{{ store.userId }}</span>
        <el-button size="small" text type="danger" @click="onLogout">退出</el-button>
      </div>
    </el-aside>
    <el-main class="main-content">
      <router-view />
    </el-main>

    <!-- 全局来电振铃弹窗 -->
    <el-dialog v-model="incomingVisible" title="来电" width="320px" :show-close="false" :close-on-click-modal="false" :close-on-press-escape="false" align-center>
      <div style="text-align: center">
        <p style="font-size: 18px; margin: 0 0 6px">{{ store.displayName(store.call.peer) }}</p>
        <p style="color: #909399; margin: 0">邀请你进行{{ store.call.mediaType === "audio" ? "语音" : "视频" }}通话…</p>
      </div>
      <template #footer>
        <el-button type="danger" :icon="Close" circle size="large" @click="onReject" />
        <el-button type="success" :icon="Phone" circle size="large" @click="onAccept" />
      </template>
    </el-dialog>
  </el-container>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { Close, Phone } from "@element-plus/icons-vue";
import { useIMStore } from "@/stores/im";

const store = useIMStore();
const route = useRoute();
const router = useRouter();

const activeMenu = computed(() => (route.path.startsWith("/contacts") ? "/contacts" : "/conversations"));

const incomingVisible = ref(false);
watch(
  () => store.call.phase,
  (phase, prev) => {
    incomingVisible.value = phase === "incoming";
    // 主叫被接听后若不在通话页，自动跳入；来电接听由 onAccept 处理。
    if (phase === "in_call" && prev === "outgoing" && route.name !== "call") {
      router.push("/call");
    }
    // 通话被对端终结时给出提示并返回上一页。
    if (phase === "idle" && store.call.reason) {
      ElMessage.info(store.call.reason);
      if (route.name === "call") {
        router.back();
      }
      store.call.reason = "";
    }
  }
);

// 被踢下线（同平台他端登录）时回到登录页。
watch(
  () => store.loggedIn,
  (v) => {
    if (!v) {
      ElMessage.warning("连接已断开或账号在他端登录");
      router.replace("/login");
    }
  }
);

async function onAccept() {
  try {
    await store.acceptCall();
    router.push("/call");
  } catch (err) {
    ElMessage.error(`接听失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

async function onReject() {
  await store.rejectCall();
}

async function onLogout() {
  await store.logout();
  router.replace("/login");
}
</script>
