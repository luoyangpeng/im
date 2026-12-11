<!--
  登录页：AdminSig 连接配置，按 Nebula UI 同设计语言重写（无 Element Plus）。
  AdminSig 密钥仅保存于 sessionStorage，关闭标签页即失效。
-->
<script setup lang="ts">
import { reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { iconSVG } from "@/icons";
import { loadSession } from "@/session";
import { useSessionStore } from "@/stores/session";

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
  const redirect = typeof route.query.redirect === "string" ? route.query.redirect : "/dashboard";
  router.replace(redirect);
}
</script>

<template>
  <div class="login-wrap">
    <div class="login-glow login-glow-a"></div>
    <div class="login-glow login-glow-b"></div>
    <div class="login-panel">
      <div class="login-brand">
        <span class="logo-mark">
          <svg viewBox="0 0 32 32" width="38" height="38">
            <defs>
              <linearGradient id="lg-login" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0" stop-color="#818CF8" />
                <stop offset="1" stop-color="#22D3EE" />
              </linearGradient>
            </defs>
            <rect width="32" height="32" rx="9" fill="url(#lg-login)" />
            <path
              d="M9.5 12.5h13M9.5 17.5h8.5"
              stroke="#fff"
              stroke-width="2.6"
              stroke-linecap="round"
            />
            <circle cx="23" cy="21.5" r="2.4" fill="#fff" opacity=".85" />
          </svg>
        </span>
        <div class="login-brand-text">
          <b>Nebula IM</b>
          <i>管理控制台</i>
        </div>
      </div>
      <p class="login-sub">使用 AdminSig 连接自建 IM 服务，管理消息、用户与运营能力</p>

      <form @submit.prevent="onSubmit">
        <div class="field">
          <label>API Base<span class="hint">（可空 = 同源）</span></label>
          <input class="input" v-model="form.apiBase" placeholder="http://127.0.0.1:8080" />
        </div>
        <div class="field">
          <label>SDKAppID <span class="req">*</span></label>
          <input class="input" v-model="form.sdkAppID" placeholder="如 1400000001" />
        </div>
        <div class="form-row">
          <div class="field">
            <label>Admin User <span class="req">*</span></label>
            <input class="input" v-model="form.adminUser" placeholder="如 administrator" />
          </div>
          <div class="field">
            <label>Key ID</label>
            <input class="input" v-model="form.keyID" placeholder="可空" />
          </div>
        </div>
        <div class="field">
          <label>Admin Secret <span class="req">*</span></label>
          <input class="input" v-model="form.secret" type="password" placeholder="管理接口签名密钥" autocomplete="off" />
        </div>

        <div class="login-error" v-if="error">
          <span v-html="iconSVG('alert', 14)"></span>{{ error }}
        </div>

        <button class="btn btn-primary login-btn" type="submit" :disabled="loading">
          <span v-html="iconSVG(loading ? 'refresh' : 'arrowRight', 15)"></span>
          {{ loading ? "连接中…" : "连接并进入控制台" }}
        </button>
        <p class="login-tip">AdminSig 仅保存于 sessionStorage，关闭标签页即失效</p>
      </form>
    </div>
  </div>
</template>

<style scoped>
.login-wrap {
  min-height: 100vh;
  display: grid;
  place-items: center;
  position: relative;
  overflow: hidden;
  background: var(--bg-app);
}
.login-glow {
  position: absolute;
  border-radius: 50%;
  filter: blur(90px);
  pointer-events: none;
}
.login-glow-a {
  width: 420px;
  height: 420px;
  top: -120px;
  left: -80px;
  background: rgba(99, 102, 241, 0.28);
}
.login-glow-b {
  width: 380px;
  height: 380px;
  bottom: -140px;
  right: -60px;
  background: rgba(34, 211, 238, 0.18);
}
.login-panel {
  position: relative;
  width: min(440px, 92vw);
  background: var(--bg-surface);
  border: 1px solid var(--border, rgba(148, 163, 216, 0.16));
  border-radius: 16px;
  padding: 30px 28px 24px;
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.35);
}
.login-brand {
  display: flex;
  align-items: center;
  gap: 12px;
}
.login-brand-text b {
  display: block;
  font-size: 20px;
  letter-spacing: 0.2px;
}
.login-brand-text i {
  font-style: normal;
  font-size: 12px;
  color: var(--text-3);
}
.login-sub {
  margin: 14px 0 20px;
  font-size: 13px;
  color: var(--text-2);
}
.field {
  margin-bottom: 14px;
}
.field label {
  display: block;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-2);
  margin-bottom: 6px;
}
.field .hint {
  font-weight: 400;
  color: var(--text-3);
}
.req {
  color: #f87171;
}
.form-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.login-error {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #f87171;
  background: rgba(248, 113, 113, 0.1);
  border: 1px solid rgba(248, 113, 113, 0.3);
  border-radius: 8px;
  padding: 8px 10px;
  margin-bottom: 14px;
}
.login-btn {
  width: 100%;
  justify-content: center;
  padding: 10px 0;
  font-size: 14px;
}
.login-tip {
  margin: 12px 0 0;
  text-align: center;
  font-size: 11px;
  color: var(--text-3);
}
</style>
