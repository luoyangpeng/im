<!--
  应用配置页：应用卡片 / 功能开关（feature_flags）/ 业务回调（Before/AfterSendMsg）。
  1:1 还原设计稿 appconfig.js；数据源 /v1/admin/apps/{sdk}/config 与 /callback。
  说明：当前仅单应用（会话 sdkAppID）；测试回调与调用日志无后端能力，静态占位。
-->
<script setup lang="ts">
import { computed, onMounted, ref } from "vue";

import { iconSVG } from "@/icons";
import { badge } from "@/ui/dom";
import { openDrawer } from "@/ui/drawer";
import { openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtNum, fmtWan } from "@/utils/format";
import {
  getAppConfig,
  getCallbackConfig,
  getDashboardSummary,
  saveAppConfig,
  saveCallbackConfig,
  type AppConfig,
  type CallbackConfig,
  type DashboardSummary,
} from "@/api/admin";
import { useSessionStore } from "@/stores/session";

const store = useSessionStore();
const sdkAppID = computed(() => store.session.sdkAppID);

const summary = ref<DashboardSummary | null>(null);
const config = ref<AppConfig | null>(null);
const callback = ref<CallbackConfig | null>(null);
const loading = ref(true);

/** FEATURES 功能开关展示映射（仅列出后端真实支持的 4 项）。 */
const FEATURES: { key: string; name: string; desc: string }[] = [
  { key: "read_receipt", name: "已读回执", desc: "单聊消息已读状态回执" },
  { key: "moderation", name: "内容审核", desc: "命中敏感词机审拦截 / 复核" },
  { key: "desk", name: "客服中心", desc: "在线客服与智能机器人协同" },
  { key: "av", name: "音视频通话", desc: "单聊音视频信令通道" },
];

function flagOn(key: string): boolean {
  const flags = config.value?.feature_flags || {};
  return flags[key] !== false;
}

async function saveConfig() {
  const cfg = config.value;
  if (!cfg) return;
  const res = await saveAppConfig(sdkAppID.value, cfg);
  if (res.code === 0) {
    toast("配置已保存，全端热生效");
  } else {
    toast(res.msg || "保存失败", "error");
  }
}

function toggleFlag(key: string) {
  const cfg = config.value;
  if (!cfg) return;
  cfg.feature_flags = { ...(cfg.feature_flags || {}), [key]: !flagOn(key) };
  const f = FEATURES.find((x) => x.key === key);
  toast(`「${f?.name || key}」已${flagOn(key) ? "开启" : "关闭"}（保存后生效）`, flagOn(key) ? "success" : "warn");
}

/* ---------------- 回调配置 ---------------- */

/** hasEvent 判断回调事件是否启用。 */
function hasEvent(name: string): boolean {
  return (callback.value?.events || []).includes(name);
}

async function saveCallback(patch: Partial<CallbackConfig>, okMsg: string) {
  const cur = callback.value;
  if (!cur) return;
  const next: CallbackConfig = { ...cur, ...patch };
  const res = await saveCallbackConfig(sdkAppID.value, next);
  if (res.code === 0) {
    callback.value = next;
    toast(okMsg);
  } else {
    toast(res.msg || "保存失败", "error");
  }
}

function toggleEvent(name: string) {
  const cur = callback.value;
  if (!cur) return;
  const events = new Set(cur.events || []);
  if (events.has(name)) events.delete(name);
  else events.add(name);
  saveCallback({ events: Array.from(events) }, `回调事件 ${name} 已${events.has(name) ? "启用" : "停用"}`);
}

function editCallbackURL() {
  const cur = callback.value;
  if (!cur) return;
  openModal({
    title: "修改回调配置",
    icon: "link",
    iconType: "brand",
    body:
      `<div class="field"><label>回调 URL<span class="req">*</span></label><input class="input" id="cb-url" value="${esc(cur.url)}" placeholder="https://biz.example.com/im/callback"></div>` +
      `<div class="field"><label>回调密钥（留空保持不变，当前 ${esc(cur.secret || "未配置")}）</label><input class="input" id="cb-secret" placeholder="输入新密钥"></div>` +
      '<div class="hint fs11 text3">需为 HTTPS 地址；修改后对所有回调事件即时生效。</div>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "保存",
        type: "btn-primary",
        icon: "check",
        onClick: async (c) => {
          const url = (document.getElementById("cb-url") as HTMLInputElement)?.value.trim() || "";
          const secret = (document.getElementById("cb-secret") as HTMLInputElement)?.value.trim() || "";
          if (!url) {
            toast("请填写回调 URL", "error");
            return;
          }
          // secret 留空时后端保留现值（见 handleSetCallback 约定）
          const res = await saveCallbackConfig(sdkAppID.value, { ...cur, url, secret });
          if (res.code === 0) {
            callback.value = { ...cur, url, secret: secret || cur.secret };
            c();
            toast("回调配置已更新");
          } else {
            toast(res.msg || "保存失败", "error");
          }
        },
      },
    ],
  });
}

function onTimeoutChange(v: string) {
  saveCallback({ timeout_ms: parseInt(v, 10) }, `回调超时已调整为 ${v} ms`);
}

function onFailModeChange(v: string) {
  saveCallback({ fail_open: v === "open" }, v === "open" ? "失败策略：放行并记录" : "失败策略：拦截发送");
}

function testCallback() {
  // TODO(S17): 测试回调无后端触发接口，静态占位
  toast("测试回调能力待后端建设", "info");
}

function openCallbackLog() {
  // TODO(S17): 回调调用日志无后端查询接口，静态占位
  openDrawer({
    title: "回调调用日志",
    sub: "callback invoke logs",
    body:
      '<div class="empty"><b>调用日志能力待后端建设</b><i>当前可通过审计日志（系统管理 → 操作日志）间接观察回调配置变更</i></div>',
  });
}

onMounted(async () => {
  try {
    const [s, cfg, cb] = await Promise.all([
      getDashboardSummary().catch(() => ({ data: undefined })),
      getAppConfig(sdkAppID.value),
      getCallbackConfig(sdkAppID.value).catch(() => ({ code: -1, msg: "", data: undefined as CallbackConfig | undefined })),
    ]);
    summary.value = s.data || null;
    if (cfg.code === 0 && cfg.data) config.value = cfg.data;
    else toast(cfg.msg || "加载应用配置失败", "error");
    if (cb.code === 0 && cb.data) callback.value = cb.data;
  } finally {
    loading.value = false;
  }
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>应用配置</h1>
        <p>多应用（租户）能力开关与业务回调管理 · 当前应用 SDKAppID {{ sdkAppID }}</p>
      </div>
      <div class="page-actions">
        <button class="btn btn-primary" id="ac-newapp" @click="toast('多应用创建能力待租户中心建设', 'info')">
          <span v-html="iconSVG('plus', 15)"></span>创建应用
        </button>
      </div>
    </div>

    <!-- 应用卡片（单应用） -->
    <div class="grid" style="grid-template-columns: repeat(auto-fit, minmax(280px, 1fr))">
      <div class="app-card cur">
        <span class="ac-icon" style="background: linear-gradient(135deg, #6366f1, #22d3ee)">当</span>
        <div class="ac-body">
          <div class="ac-name">当前应用 <span v-html="badge('brand', '当前应用', true)"></span></div>
          <div class="ac-meta">SDKAppID {{ sdkAppID }} · 生产环境</div>
          <div class="ac-stats">
            <div class="ac-stat">
              <b>{{ fmtNum(summary?.online ?? 0) }}</b><i>当前在线</i>
            </div>
            <div class="ac-stat">
              <b>{{ fmtWan(summary?.msg_today ?? 0) }}</b><i>今日消息</i>
            </div>
            <div class="ac-stat">
              <b>{{ fmtNum(summary?.new_users_today ?? 0) }}</b><i>今日新增</i>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 功能开关 -->
    <div class="mt14">
      <div class="card">
        <div class="card-head">
          <span class="card-title">
            <span v-html="iconSVG('zap', 16)"></span>功能开关<span class="sub">PUT /v1/admin/apps/{sdk_app_id}/config · 热生效</span>
          </span>
          <div class="card-extra">
            <button class="btn btn-primary btn-sm" @click="saveConfig" :disabled="!config">
              <span v-html="iconSVG('check', 13)"></span>保存配置
            </button>
          </div>
        </div>
        <div class="card-body" style="padding-top: 4px" v-if="config">
          <div class="grid" style="grid-template-columns: 1fr 1fr; column-gap: 34px">
            <div class="switch-row" style="border-bottom: 1px dashed var(--border)" v-for="f in FEATURES" :key="f.key">
              <div class="sr-meta">
                <b>{{ f.name }}</b>
                <i>{{ f.desc }}</i>
              </div>
              <span class="switch" :class="{ on: flagOn(f.key) }" @click="toggleFlag(f.key)"></span>
            </div>
          </div>
          <div class="sec-title">高级配置</div>
          <div class="form-row">
            <div class="field">
              <label>多端登录策略</label>
              <select class="select" v-model="config.multi_login_policy">
                <option value="kick_same_platform">同平台互踢（默认）</option>
                <option value="allow_multi">允许多端同时在线</option>
                <option value="kick_all">全端互踢（仅保留最新登录）</option>
              </select>
            </div>
            <div class="field">
              <label>消息漫游保留天数（1-3650）</label>
              <input class="input" type="number" min="1" max="3650" v-model.number="config.retention_days" />
            </div>
          </div>
        </div>
        <div class="card-body" v-else>
          <div class="empty"><b>{{ loading ? "加载中…" : "配置加载失败" }}</b></div>
        </div>
      </div>
    </div>

    <!-- 业务回调 -->
    <div class="sec-title" style="font-size: 13px; margin: 22px 0 12px">业务回调</div>
    <div class="dash-grid" style="grid-template-columns: 1fr 1fr" v-if="callback">
      <div class="card" v-for="ev in [
        { name: 'BeforeSendMsg', desc: '消息投递前调用，业务方可拦截或改写内容（同步阻塞，注意控制耗时）。' },
        { name: 'AfterSendMsg', desc: '消息投递后异步通知，用于业务侧落库、统计与审计。' },
      ]" :key="ev.name">
        <div class="card-head">
          <span class="card-title"><span v-html="iconSVG('webhook', 16)"></span>{{ ev.name }} 回调</span>
          <span v-html="hasEvent(ev.name) ? badge('success', '已启用', true) : badge('neutral', '已停用', true)"></span>
        </div>
        <div class="card-body">
          <p class="text2 fs12 mb14">{{ ev.desc }}</p>
          <div class="field">
            <label>回调地址</label>
            <div class="cb-url">
              <span v-html="iconSVG('link', 13)"></span>
              <span style="flex: 1">{{ callback.url || "未配置" }}</span>
              <button class="link-btn" @click="editCallbackURL">
                <span v-html="iconSVG('edit', 12)"></span>修改
              </button>
            </div>
          </div>
          <div class="form-row">
            <div class="field">
              <label>超时时间</label>
              <select class="select" :value="String(callback.timeout_ms)" @change="onTimeoutChange(($event.target as HTMLSelectElement).value)">
                <option v-for="t in [500, 800, 1200, 2000]" :key="t" :value="String(t)">{{ t }} ms</option>
              </select>
            </div>
            <div class="field">
              <label>失败策略</label>
              <select class="select" :value="callback.fail_open ? 'open' : 'closed'" @change="onFailModeChange(($event.target as HTMLSelectElement).value)">
                <option value="open">失败放行并记录</option>
                <option value="closed">失败拦截发送</option>
              </select>
            </div>
          </div>
          <div class="mini-kv">
            <span class="k">重试次数</span>
            <span class="v">至多 {{ callback.retry_max }} 次</span>
          </div>
          <div class="flex gap10 mt14">
            <span class="switch" :class="{ on: hasEvent(ev.name) }" @click="toggleEvent(ev.name)"></span>
            <button class="btn btn-ghost btn-sm" @click="testCallback">
              <span v-html="iconSVG('zap', 13)"></span>发送测试回调
            </button>
            <button class="btn btn-ghost btn-sm" @click="openCallbackLog">
              <span v-html="iconSVG('history', 13)"></span>调用日志
            </button>
          </div>
        </div>
      </div>
    </div>
    <div class="card" v-else>
      <div class="card-body">
        <div class="empty"><b>{{ loading ? "加载中…" : "回调配置不可用" }}</b></div>
      </div>
    </div>
  </div>
</template>
