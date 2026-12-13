<template>
  <div class="login-page">
    <div class="login-shell">
      <div class="login-hero">
        <div>
          <div class="login-hero-brand">自建 IM</div>
          <p class="login-hero-desc">
            对标腾讯云 Chat UIKit 桌面端体验：会话、单聊、联系人与音视频信令，开箱即可互发消息。
          </p>
        </div>
        <ol class="login-hero-steps">
          <li>
            <span class="step-num">1</span>
            <span>用快捷账号登录（如 u_a），再开一个窗口登录 u_b</span>
          </li>
          <li>
            <span class="step-num">2</span>
            <span>在会话列表点击 + 发起会话，体验文本 / 图片 / 撤回 / 已读</span>
          </li>
          <li>
            <span class="step-num">3</span>
            <span>联系人页互加好友；聊天工具栏可发起语音 / 视频通话信令</span>
          </li>
        </ol>
      </div>

      <div class="login-form-panel">
        <h2 class="login-title">登录</h2>
        <p class="login-subtitle">本地签发测试 UserSig，仅用于联调（生产须由业务服务端签发）</p>
        <div class="login-quick">
          快捷账号：
          <el-button size="small" text type="primary" @click="form.userId = 'u_a'">u_a</el-button>
          <el-button size="small" text type="primary" @click="form.userId = 'u_b'">u_b</el-button>
          <el-button size="small" text type="primary" @click="form.userId = 'u_c'">u_c</el-button>
        </div>
        <el-form :model="form" label-position="top" @submit.prevent>
          <el-form-item label="WS 地址">
            <el-input v-model="form.wsUrl" placeholder="ws://127.0.0.1:8080/ws" />
          </el-form-item>
          <el-form-item label="SDKAppID">
            <el-input v-model="form.sdkAppId" placeholder="10001" />
          </el-form-item>
          <el-form-item label="UserID">
            <el-input v-model="form.userId" placeholder="u_a" />
          </el-form-item>
          <el-form-item label="测试密钥">
            <el-input v-model="form.secret" type="password" show-password placeholder="dev_secret_change_me" />
          </el-form-item>
          <el-button type="primary" style="width: 100%" size="large" :loading="loading" @click="onLogin">
            登录
          </el-button>
        </el-form>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { useIMStore } from "@/stores/im";

const store = useIMStore();
const router = useRouter();
const route = useRoute();

const form = reactive({
  wsUrl: "ws://127.0.0.1:8080/ws",
  sdkAppId: "10001",
  userId: "u_a",
  secret: "dev_secret_change_me",
});
const loading = ref(false);

async function onLogin() {
  if (!form.wsUrl || !form.sdkAppId || !form.userId || !form.secret) {
    ElMessage.warning("请完整填写连接信息");
    return;
  }
  loading.value = true;
  try {
    await store.login({ ...form });
    ElMessage.success(`欢迎，${form.userId}`);
    const redirect = typeof route.query.redirect === "string" ? route.query.redirect : "/conversations";
    router.replace(redirect);
  } catch (err) {
    ElMessage.error(`登录失败：${err instanceof Error ? err.message : String(err)}`);
  } finally {
    loading.value = false;
  }
}
</script>

<style scoped>
.login-form-panel :deep(.el-form-item) {
  margin-bottom: 12px;
}

.login-form-panel :deep(.el-form-item__label) {
  font-weight: 500;
  color: var(--im-text-secondary);
}
</style>
