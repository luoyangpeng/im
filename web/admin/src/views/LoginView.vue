<template>
  <div class="login-wrap">
    <div class="login-panel">
      <h1>IM 管理后台</h1>
      <p class="muted">使用 AdminSig 连接自建 IM 服务（企业级一期）</p>
      <el-form label-position="top" @submit.prevent="onSubmit">
        <el-form-item label="API Base（可空=同源）">
          <el-input v-model="form.apiBase" placeholder="http://127.0.0.1:8080" />
        </el-form-item>
        <el-form-item label="SDKAppID" required>
          <el-input v-model="form.sdkAppID" />
        </el-form-item>
        <el-form-item label="Admin User" required>
          <el-input v-model="form.adminUser" />
        </el-form-item>
        <el-form-item label="Key ID">
          <el-input v-model="form.keyID" />
        </el-form-item>
        <el-form-item label="Admin Secret" required>
          <el-input v-model="form.secret" type="password" show-password />
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" class="mb" />
        <el-button type="primary" native-type="submit" :loading="loading" style="width: 100%">
          连接并进入控制台
        </el-button>
      </el-form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useSessionStore } from "@/stores/session";
import { loadSession } from "@/session";

const router = useRouter();
const route = useRoute();
const store = useSessionStore();
const loading = ref(false);
const error = ref("");
const form = reactive({ ...loadSession() });

async function onSubmit() {
  error.value = "";
  if (!form.sdkAppID || !form.adminUser || !form.secret) {
    error.value = "请填写 SDKAppID / Admin User / Secret";
    return;
  }
  loading.value = true;
  store.persist({ ...form });
  const ok = await store.probe();
  loading.value = false;
  if (!ok) {
    error.value = store.lastError || "连接失败";
    return;
  }
  const redirect = typeof route.query.redirect === "string" ? route.query.redirect : "/overview";
  router.replace(redirect);
}
</script>

<style scoped>
.login-wrap {
  min-height: 100vh;
  display: grid;
  place-items: center;
  background:
    radial-gradient(circle at 20% 20%, rgba(37, 99, 235, 0.18), transparent 40%),
    radial-gradient(circle at 80% 0%, rgba(14, 165, 233, 0.16), transparent 35%),
    linear-gradient(160deg, #0f172a, #1e293b 45%, #0f1c2e);
}
.login-panel {
  width: min(440px, 92vw);
  background: #fff;
  border-radius: 12px;
  padding: 28px;
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.25);
}
h1 {
  margin: 0 0 8px;
  font-size: 24px;
}
.mb {
  margin-bottom: 12px;
}
</style>
