<template>
  <div class="login-page">
    <el-card class="login-card" shadow="always">
      <h2 class="login-title">自建 IM Web Demo</h2>
      <p class="login-subtitle">快速跑通单聊 / 会话 / 好友 / 音视频信令（对标腾讯云 IM Demo）</p>
      <div class="login-quick">
        快捷账号：
        <el-button size="small" text type="primary" @click="form.userId = 'u_a'">u_a</el-button>
        <el-button size="small" text type="primary" @click="form.userId = 'u_b'">u_b</el-button>
        <el-button size="small" text type="primary" @click="form.userId = 'u_c'">u_c</el-button>
        （开两个浏览器窗口各登一个即可互聊）
      </div>
      <el-form :model="form" label-width="92px" @submit.prevent>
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
        <el-alert
          type="warning"
          :closable="false"
          title="测试密钥仅用于本地调试签发 UserSig，生产环境必须由业务服务端签发"
          style="margin-bottom: 16px"
        />
        <el-button type="primary" style="width: 100%" size="large" :loading="loading" @click="onLogin">
          登录
        </el-button>
      </el-form>
    </el-card>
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

// 默认值对齐 configs/config.yaml 的开发配置，开箱即可跑通。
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
