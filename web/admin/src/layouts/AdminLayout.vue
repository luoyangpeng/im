<!--
  管理后台主布局：侧边栏（分组菜单 / 节点卡片）+ 顶栏（折叠 / 全局搜索 / 应用切换 / 主题 / 通知 / 管理员）。
  结构与样式 1:1 还原设计稿 index.html + router.js 顶栏装配逻辑。
-->
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { iconSVG } from "@/icons";
import { avatarClass, avatarLetter, esc, timeAgo } from "@/utils/format";
import { getTheme, toggleTheme } from "@/ui/theme";
import { openDrawer } from "@/ui/drawer";
import { confirmModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import {
  getDashboardEvents,
  getDashboardSummary,
  listAccounts,
  listGroups,
  listNodes,
  type DashboardEvent,
} from "@/api/admin";
import { useSessionStore } from "@/stores/session";

const router = useRouter();
const route = useRoute();
const store = useSessionStore();

/* ---------------- 菜单配置（对应设计稿 MENU） ---------------- */

interface MenuItem {
  key: string;
  name: string;
  icon: string;
  badge?: () => number;
}

const MENU: { group: string; items: MenuItem[] }[] = [
  { group: "概览", items: [{ key: "dashboard", name: "数据概览", icon: "grid" }] },
  {
    group: "用户与消息",
    items: [
      { key: "users", name: "用户管理", icon: "users" },
      { key: "messages", name: "消息管理", icon: "message" },
      // TODO(S17): 入群申请审批无后端能力，角标暂不展示
      { key: "groups", name: "群组管理", icon: "chat", badge: () => 0 },
    ],
  },
  {
    group: "安全合规",
    items: [
      { key: "moderation", name: "内容审核", icon: "shield", badge: () => moderationBadge.value },
    ],
  },
  {
    group: "业务运营",
    items: [
      { key: "calls", name: "音视频通话", icon: "phone" },
      { key: "desk", name: "客服中心", icon: "headset" },
      { key: "push", name: "推送运营", icon: "megaphone" },
    ],
  },
  {
    group: "配置中心",
    items: [
      { key: "appconfig", name: "应用配置", icon: "settings" },
      { key: "system", name: "系统管理", icon: "server" },
    ],
  },
];

const moderationBadge = ref(0);

const activeKey = computed(() => String(route.name || "dashboard"));

function navTo(key: string) {
  if (key !== activeKey.value) router.push({ name: key });
}

/* ---------------- 侧边栏 ---------------- */

const collapsed = ref(false);

function toggleCollapse() {
  collapsed.value = !collapsed.value;
  // 折叠动画结束后触发 resize，驱动图表重绘
  setTimeout(() => window.dispatchEvent(new Event("resize")), 300);
}

const nodeInfo = reactive({ nodeID: "im-node-01", role: "im", regionID: "-", uptime: "-" });

async function loadNode() {
  try {
    const res = await listNodes();
    const n = res.data?.nodes?.[0];
    if (n) {
      nodeInfo.nodeID = n.node_id;
      nodeInfo.role = n.role || "im";
      nodeInfo.regionID = n.region_id || "-";
      const started = Date.parse(n.started_at);
      if (!Number.isNaN(started)) {
        const sec = Math.max(0, Math.floor((Date.now() - started) / 1000));
        const d = Math.floor(sec / 86400);
        const h = Math.floor((sec % 86400) / 3600);
        nodeInfo.uptime = d > 0 ? `${d}d${h}h` : `${Math.floor(sec / 3600)}h`;
      }
    }
  } catch {
    /* 节点接口不可用时保持默认占位 */
  }
}

/* ---------------- 顶栏 ---------------- */

const themeTick = ref(0); // 主题变化时强制重算图标
const themeIcon = computed(() => {
  themeTick.value; // 建立响应式依赖
  return getTheme() === "dark" ? "sun" : "moon";
});
const themeTitle = computed(() => {
  themeTick.value;
  return getTheme() === "dark" ? "切换到浅色" : "切换到深色";
});

function onToggleTheme() {
  toggleTheme();
}

function onThemeChange() {
  themeTick.value++;
}

/* 通知 */
const notifyCount = ref(0);
let notifyEvents: DashboardEvent[] = [];

async function loadNotify() {
  try {
    const res = await getDashboardEvents(10);
    notifyEvents = res.data?.events || [];
    notifyCount.value = notifyEvents.length;
  } catch {
    /* 忽略通知加载失败 */
  }
}

function eventColor(e: DashboardEvent): string {
  if (e.kind === "moderation") return "c-warning";
  if (/fail|error|删除|解散/.test(e.action + e.detail)) return "c-danger";
  if (/创建|导入|成功/.test(e.action)) return "c-success";
  return "c-brand";
}

function openNotify() {
  const items = notifyEvents
    .map(
      (e) =>
        `<div class="tl-item ${eventColor(e)}">` +
        `<div class="tl-text"><b>${esc(e.action || e.kind)}</b><br>` +
        `<span class="text2">${esc(e.actor)}${e.target ? " · " + esc(e.target) : ""}${e.detail ? " · " + esc(e.detail) : ""}</span></div>` +
        `<div class="tl-time">${timeAgo(e.created_at)}</div></div>`,
    )
    .join("");
  openDrawer({
    title: "通知中心",
    sub: `最近 ${notifyEvents.length} 条动态`,
    body:
      notifyEvents.length > 0
        ? `<div class="timeline">${items}</div>`
        : '<div class="gs-empty" style="padding:40px 0">暂无动态</div>',
    foot: '<button class="btn btn-ghost" id="nf-read">全部已读</button>',
    onMount(wrap, close) {
      const btn = wrap.querySelector("#nf-read") as HTMLButtonElement | null;
      if (btn)
        btn.onclick = () => {
          close();
          toast("已将全部通知标记为已读");
          notifyCount.value = 0;
        };
    },
  });
}

/* 应用切换器（当前仅单应用，面板保留设计结构） */
const appPanelOpen = ref(false);

function toggleAppPanel() {
  appPanelOpen.value = !appPanelOpen.value;
}

/* 全局搜索 */
const searchInput = ref("");
const searchOpen = ref(false);
const searchUsers = ref<{ user_id: string }[]>([]);
const searchGroups = ref<{ group_id: string; name?: string; member_count?: number }[]>([]);
let searchTimer: ReturnType<typeof setTimeout> | undefined;

function doSearch() {
  const q = searchInput.value.trim();
  if (!q) {
    searchOpen.value = false;
    return;
  }
  if (searchTimer) clearTimeout(searchTimer);
  searchTimer = setTimeout(async () => {
    try {
      const [u, g] = await Promise.all([
        listAccounts(q, "", 4).catch(() => ({ data: undefined })),
        listGroups(q, "", "", 3).catch(() => ({ data: undefined })),
      ]);
      searchUsers.value = (u.data?.accounts || []).slice(0, 4);
      searchGroups.value = (g.data?.groups || []).slice(0, 3);
      searchOpen.value = true;
    } catch {
      searchUsers.value = [];
      searchGroups.value = [];
      searchOpen.value = true;
    }
  }, 280);
}

function closeSearchLater() {
  setTimeout(() => {
    searchOpen.value = false;
  }, 180);
}

function hitUser(userID: string) {
  searchOpen.value = false;
  searchInput.value = "";
  router.push({ name: "users", query: { focus: userID } });
}

function hitGroup(groupID: string) {
  searchOpen.value = false;
  searchInput.value = "";
  router.push({ name: "groups", query: { focus: groupID } });
}

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    const input = document.getElementById("gs-input") as HTMLInputElement | null;
    if (input) input.focus();
  }
}

function onDocClick(e: MouseEvent) {
  const target = e.target as HTMLElement;
  if (!target.closest(".app-switcher")) appPanelOpen.value = false;
}

/* 管理员 chip / 退出登录 */
const adminUser = computed(() => store.session.adminUser || "admin");

function onLogout() {
  confirmModal({
    title: "退出登录",
    icon: "logout",
    danger: false,
    desc: "退出后将清除本标签页保存的 AdminSig 会话配置，需要重新填写才能继续访问。",
    okText: "退出登录",
    onOk() {
      store.logout();
      toast("已退出登录", "info");
      router.push({ name: "login" });
    },
  });
}

/* ---------------- 生命周期 ---------------- */

onMounted(() => {
  loadNode();
  loadNotify();
  getDashboardSummary()
    .then((res) => {
      moderationBadge.value = res.data?.moderation_hits_today || 0;
    })
    .catch(() => {});
  document.addEventListener("keydown", onGlobalKeydown);
  document.addEventListener("click", onDocClick);
  document.addEventListener("themechange", onThemeChange);
});

onBeforeUnmount(() => {
  document.removeEventListener("keydown", onGlobalKeydown);
  document.removeEventListener("click", onDocClick);
  document.removeEventListener("themechange", onThemeChange);
  if (searchTimer) clearTimeout(searchTimer);
});
</script>

<template>
  <div class="app" :class="{ collapsed }">
    <!-- 侧边栏 -->
    <aside class="sidebar" id="sidebar">
      <div class="sidebar-logo" id="sidebar-logo">
        <span class="logo-mark">
          <svg viewBox="0 0 32 32" width="30" height="30">
            <defs>
              <linearGradient id="lg1" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0" stop-color="#818CF8" />
                <stop offset="1" stop-color="#22D3EE" />
              </linearGradient>
            </defs>
            <rect width="32" height="32" rx="9" fill="url(#lg1)" />
            <path
              d="M9.5 12.5h13M9.5 17.5h8.5"
              stroke="#fff"
              stroke-width="2.6"
              stroke-linecap="round"
            />
            <circle cx="23" cy="21.5" r="2.4" fill="#fff" opacity=".85" />
          </svg>
        </span>
        <span class="logo-text">
          <b>Nebula IM</b>
          <i>管理控制台</i>
        </span>
      </div>
      <nav class="sidebar-nav" id="sidebar-nav">
        <div class="nav-group" v-for="g in MENU" :key="g.group">
          <div class="nav-group-title">{{ g.group }}</div>
          <a
            class="nav-item"
            :class="{ active: activeKey === it.key }"
            v-for="it in g.items"
            :key="it.key"
            @click.prevent="navTo(it.key)"
            href="#"
          >
            <span v-html="iconSVG(it.icon, 18)"></span>
            <span>{{ it.name }}</span>
            <span class="nav-badge" v-if="it.badge && it.badge() > 0">{{ it.badge!() }}</span>
          </a>
        </div>
      </nav>
      <div class="sidebar-foot">
        <div class="node-card" id="node-card">
          <span class="node-dot"></span>
          <div class="node-info">
            <b>节点 {{ nodeInfo.nodeID }}</b>
            <i>{{ nodeInfo.role }} · {{ nodeInfo.regionID }}</i>
          </div>
          <span class="node-uptime">{{ nodeInfo.uptime }}</span>
        </div>
      </div>
    </aside>

    <!-- 主区域 -->
    <div class="main">
      <header class="topbar">
        <button
          class="icon-btn"
          id="btn-collapse"
          title="折叠菜单"
          @click="toggleCollapse"
          v-html="iconSVG(collapsed ? 'expand' : 'collapse', 18)"
        ></button>
        <div class="global-search" id="global-search">
          <span class="gs-icon" v-html="iconSVG('search', 15)"></span>
          <input
            type="text"
            id="gs-input"
            placeholder="搜索用户 ID / 群 ID…"
            autocomplete="off"
            v-model="searchInput"
            @input="doSearch"
            @focus="doSearch"
            @blur="closeSearchLater"
          />
          <kbd>Ctrl K</kbd>
          <div class="gs-panel" id="gs-panel" :class="{ open: searchOpen }">
            <template v-if="searchUsers.length">
              <div class="gs-group-label">用户</div>
              <div
                class="gs-hit"
                v-for="u in searchUsers"
                :key="u.user_id"
                @mousedown.prevent="hitUser(u.user_id)"
              >
                <span class="avatar" :class="avatarClass(u.user_id)">{{ avatarLetter(u.user_id) }}</span>
                <div>
                  <div class="fw6 fs12">{{ u.user_id }}</div>
                  <div class="fs11 text3">{{ u.user_id }}</div>
                </div>
                <span class="gs-type">用户详情 →</span>
              </div>
            </template>
            <template v-if="searchGroups.length">
              <div class="gs-group-label">群组</div>
              <div
                class="gs-hit"
                v-for="g in searchGroups"
                :key="g.group_id"
                @mousedown.prevent="hitGroup(g.group_id)"
              >
                <span class="avatar" :class="avatarClass(g.group_id)">{{
                  avatarLetter(g.name || g.group_id)
                }}</span>
                <div>
                  <div class="fw6 fs12">{{ g.name || g.group_id }}</div>
                  <div class="fs11 text3">{{ g.group_id }} · {{ g.member_count || 0 }} 人</div>
                </div>
                <span class="gs-type">群详情 →</span>
              </div>
            </template>
            <div class="gs-empty" v-if="!searchUsers.length && !searchGroups.length">
              未找到「{{ searchInput }}」相关结果
            </div>
          </div>
        </div>
        <div class="topbar-right">
          <div class="app-switcher" id="app-switcher" title="切换应用" @click.stop="toggleAppPanel">
            <span class="as-dot"></span>
            <span class="as-name">当前应用</span>
            <span class="as-id">SDKAppID {{ store.session.sdkAppID }}</span>
            <span class="as-caret" v-html="iconSVG('chevronDown', 14)"></span>
            <div class="as-panel" id="as-panel" :class="{ open: appPanelOpen }">
              <div class="as-item">
                <span class="as-app-icon" style="background: linear-gradient(135deg, #6366f1, #22d3ee)">当</span>
                <div>
                  <b>当前应用</b>
                  <i>SDKAppID {{ store.session.sdkAppID }} · 生产</i>
                </div>
                <span class="as-check" v-html="iconSVG('check', 16)"></span>
              </div>
            </div>
          </div>
          <button
            class="icon-btn"
            id="btn-theme"
            :title="themeTitle"
            @click="onToggleTheme"
            v-html="iconSVG(themeIcon, 18)"
          ></button>
          <button class="icon-btn has-badge" id="btn-notify" title="通知" @click="openNotify">
            <span v-html="iconSVG('bell', 18)"></span>
            <span class="badge-dot" v-if="notifyCount > 0">{{ notifyCount }}</span>
          </button>
          <div class="admin-chip" title="退出登录" @click="onLogout">
            <span class="avatar avatar-gradient">{{ avatarLetter(adminUser) }}</span>
            <div class="admin-meta">
              <b>{{ adminUser }}</b>
              <i>管理员</i>
            </div>
          </div>
        </div>
      </header>
      <main class="page" id="page">
        <router-view />
      </main>
    </div>
  </div>
</template>
