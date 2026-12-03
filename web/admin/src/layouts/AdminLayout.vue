<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="brand">
        <div class="brand-title">IM Console</div>
        <div class="brand-sub">{{ sessionStore.session.sdkAppID }}</div>
      </div>
      <el-menu :default-active="active" router background-color="#0f1c2e" text-color="#cbd5e1" active-text-color="#fff">
        <el-menu-item v-for="item in menus" :key="item.path" :index="item.path">
          <el-icon><component :is="item.icon" /></el-icon>
          <span>{{ item.label }}</span>
        </el-menu-item>
      </el-menu>
    </el-aside>
    <el-container>
      <el-header class="header">
        <div class="header-left">
          <span class="env-tag">AdminSig 直连</span>
          <span class="muted">{{ sessionStore.session.adminUser }}</span>
        </div>
        <div class="header-right">
          <el-button text type="primary" @click="$router.push('/settings')">连接设置</el-button>
          <el-button text type="danger" @click="onLogout">退出</el-button>
        </div>
      </el-header>
      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import {
  Bell,
  ChatDotRound,
  DataAnalysis,
  Key,
  Setting,
  User,
  Warning,
  OfficeBuilding,
} from "@element-plus/icons-vue";
import { useSessionStore } from "@/stores/session";

const route = useRoute();
const router = useRouter();
const sessionStore = useSessionStore();

const menus = [
  { path: "/overview", label: "概览", icon: DataAnalysis },
  { path: "/app", label: "应用配置", icon: OfficeBuilding },
  { path: "/accounts", label: "账号管理", icon: User },
  { path: "/messages", label: "消息运维", icon: ChatDotRound },
  { path: "/groups", label: "群组管理", icon: Bell },
  { path: "/moderation", label: "内容审核", icon: Warning },
  { path: "/push", label: "运营推送", icon: Key },
  { path: "/settings", label: "连接设置", icon: Setting },
];

const active = computed(() => route.path);

function onLogout() {
  sessionStore.logout();
  router.push("/login");
}
</script>

<style scoped>
.layout {
  min-height: 100vh;
}
.aside {
  background: var(--im-sidebar);
  color: #fff;
}
.brand {
  padding: 20px 16px 12px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}
.brand-title {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: 0.02em;
}
.brand-sub {
  margin-top: 4px;
  font-size: 12px;
  color: #94a3b8;
}
.header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: #fff;
  border-bottom: 1px solid #e5e7eb;
}
.header-left,
.header-right {
  display: flex;
  align-items: center;
  gap: 12px;
}
.env-tag {
  display: inline-flex;
  padding: 2px 8px;
  border-radius: 4px;
  background: #eff6ff;
  color: #1d4ed8;
  font-size: 12px;
}
.main {
  padding: 20px;
}
:deep(.el-menu) {
  border-right: none;
}
:deep(.el-menu-item.is-active) {
  background: var(--im-sidebar-active) !important;
}
</style>
