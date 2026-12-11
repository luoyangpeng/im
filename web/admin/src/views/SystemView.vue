<!--
  系统管理页：灰度迁移（bridge 路由）/ 操作日志（审计）/ 集群与密钥。
  1:1 还原设计稿 system.js；数据源 /v1/admin/bridge/routes、/v1/admin/audit-logs、/v1/admin/nodes、/v1/admin/keys。
  说明：密钥轮换无后端能力，按钮仅提示；节点仅展示进程 runtime 指标（不采集机器 CPU）。
-->
<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";

import { iconSVG } from "@/icons";
import { badge, userCell } from "@/ui/dom";
import { confirmModal, openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { fmtNum, fmtTime, timeAgo } from "@/utils/format";
import {
  listAuditLogs,
  listBridgeRoutes,
  listKeys,
  listNodes,
  updateBridgeRoutes,
  type AuditLog,
  type KeyItem,
  type NodeItem,
} from "@/api/admin";

const state = reactive({ tab: "bridge" as "bridge" | "logs" | "infra" });

/* ---------------- 灰度迁移 ---------------- */

interface RouteRow {
  user_id: string;
  provider: string;
}

const routes = ref<RouteRow[]>([]);
const selfCount = ref(0);
const totalAccounts = ref(0);
const bridgeLoading = ref(false);
const bridgePage = ref(1);
const bridgeCursors = ref<string[]>([""]);
const bridgeHasMore = ref(false);

const selfPct = computed(() =>
  totalAccounts.value > 0 ? Math.round((selfCount.value / totalAccounts.value) * 100) : 0,
);

async function loadBridge(p: number) {
  bridgeLoading.value = true;
  try {
    const res = await listBridgeRoutes(bridgeCursors.value[p - 1] || "", 10);
    if (res.code !== 0) {
      toast(res.msg || "加载灰度路由失败", "error");
      return;
    }
    routes.value = res.data?.routes || [];
    selfCount.value = res.data?.self_count || 0;
    totalAccounts.value = res.data?.total_accounts || 0;
    bridgeHasMore.value = !!res.data?.has_more;
    bridgePage.value = p;
  } catch (e) {
    toast("加载灰度路由失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    bridgeLoading.value = false;
  }
}

function bridgeNext() {
  if (!bridgeHasMore.value || !routes.value.length) return;
  bridgeCursors.value[bridgePage.value] = routes.value[routes.value.length - 1].user_id;
  loadBridge(bridgePage.value + 1);
}

function bridgePrev() {
  if (bridgePage.value > 1) loadBridge(bridgePage.value - 1);
}

function switchRoute(r: RouteRow) {
  const toSelf = r.provider !== "self";
  confirmModal({
    title: "调整灰度路由",
    icon: "swap",
    danger: false,
    desc: `确认将用户 <b>${r.user_id}</b> 的消息路由切换至 <b>${toSelf ? "自建集群" : "腾讯云"}</b>？切换实时生效，bridge 层保证双向消息不丢失。`,
    okText: "确认切换",
    async onOk() {
      const res = await updateBridgeRoutes(toSelf ? [r.user_id] : [], toSelf ? [] : [r.user_id]);
      if (res.code === 0) {
        r.provider = toSelf ? "self" : "tencent";
        toast(`路由已切换：${r.user_id} → ${toSelf ? "自建集群" : "腾讯云"}`);
        loadBridge(bridgePage.value);
      } else {
        toast(res.msg || "切换失败", "error");
      }
    },
  });
}

function openBatchSwitch() {
  openModal({
    title: "批量切流至自建集群",
    icon: "zap",
    iconType: "brand",
    wide: true,
    body:
      '<p class="m-desc" style="margin-bottom:12px">每行一个用户 ID，切换实时生效（PUT /v1/admin/bridge/routes）。</p>' +
      '<textarea class="textarea" id="bs-ids" style="min-height:140px;font-family:Consolas,monospace" placeholder="u_10001&#10;u_10002"></textarea>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "开始切流",
        type: "btn-primary",
        icon: "swap",
        onClick: async (c) => {
          const text = (document.getElementById("bs-ids") as HTMLTextAreaElement)?.value || "";
          const ids = text.split("\n").map((s) => s.trim()).filter(Boolean);
          if (!ids.length) {
            toast("请粘贴用户 ID 清单", "error");
            return;
          }
          const res = await updateBridgeRoutes(ids, []);
          if (res.code === 0) {
            c();
            toast(`批量切流完成：${ids.length} 名用户已切入自建集群`);
            loadBridge(1);
            bridgeCursors.value = [""];
          } else {
            toast(res.msg || "切流失败", "error");
          }
        },
      },
    ],
  });
}

/* ---------------- 操作日志 ---------------- */

const logs = ref<AuditLog[]>([]);
const logsLoading = ref(false);
const logsPage = ref(1);
const logsCursors = ref<string[]>([""]);
const logsHasMore = ref(false);
const logQ = ref("");

async function loadLogs(p: number) {
  logsLoading.value = true;
  try {
    const res = await listAuditLogs("", "", logsCursors.value[p - 1] || "", 12);
    if (res.code !== 0) {
      toast(res.msg || "加载操作日志失败", "error");
      return;
    }
    logs.value = res.data?.logs || [];
    logsHasMore.value = !!res.data?.has_more;
    logsPage.value = p;
  } catch (e) {
    toast("加载操作日志失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    logsLoading.value = false;
  }
}

function logsNext() {
  if (!logsHasMore.value || !logs.value.length) return;
  logsCursors.value[logsPage.value] = String(logs.value[logs.value.length - 1].id);
  loadLogs(logsPage.value + 1);
}

function logsPrev() {
  if (logsPage.value > 1) loadLogs(logsPage.value - 1);
}

/** filteredLogs 前端过滤当前页（后端支持 operator/action 精确过滤，此处做模糊搜索）。 */
const filteredLogs = computed(() => {
  const kw = logQ.value.trim().toLowerCase();
  if (!kw) return logs.value;
  return logs.value.filter((l) =>
    `${l.operator} ${l.action} ${l.target} ${l.detail} ${l.ip}`.toLowerCase().includes(kw),
  );
});

function logResultBadge(r: string): string {
  return r === "ok" ? badge("success", "成功", true) : badge("warning", "失败", true);
}

/* ---------------- 集群与密钥 ---------------- */

const nodes = ref<NodeItem[]>([]);
const keys = ref<KeyItem[]>([]);
const infraLoading = ref(false);

/** memMB 内存字节数转 MB 展示。 */
function memMB(b: number): string {
  return (b / 1024 / 1024).toFixed(1) + " MB";
}

/** uptimeOf 由启动时间计算运行时长。 */
function uptimeOf(startedAt: string): string {
  const t = Date.parse(startedAt);
  if (Number.isNaN(t)) return "-";
  const sec = Math.max(0, Math.floor((Date.now() - t) / 1000));
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  return `${m} 分`;
}

async function loadInfra() {
  infraLoading.value = true;
  try {
    const [n, k] = await Promise.all([
      listNodes().catch(() => ({ code: -1, msg: "", data: undefined as { nodes: NodeItem[] } | undefined })),
      listKeys().catch(() => ({ code: -1, msg: "", data: undefined as { keys: KeyItem[] } | undefined })),
    ]);
    if (n.code === 0) nodes.value = n.data?.nodes || [];
    else toast(n.msg || "加载节点失败", "error");
    if (k.code === 0) keys.value = k.data?.keys || [];
    else toast(k.msg || "加载密钥失败", "error");
  } finally {
    infraLoading.value = false;
  }
}

function rotateKey() {
  confirmModal({
    title: "轮换 AdminSig 密钥",
    icon: "key",
    desc: "密钥轮换需更新服务端密钥配置并滚动重启，当前版本暂不支持在线轮换（仅提示，不落变更）。",
    okText: "我知道了",
    onOk() {
      // TODO(S17): 密钥轮换无后端能力，仅提示
      toast("请通过配置中心更新密钥并滚动重启节点", "info");
    },
  });
}

function switchTab(tab: "bridge" | "logs" | "infra") {
  state.tab = tab;
  if (tab === "logs" && !logs.value.length) loadLogs(1);
  if (tab === "infra" && !nodes.value.length && !keys.value.length) loadInfra();
}

onMounted(() => {
  loadBridge(1);
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>系统管理</h1>
        <p>迁移双轨灰度控制、管理员审计日志、集群与密钥管理</p>
      </div>
      <div class="page-actions">
        <div class="seg" id="sys-seg">
          <button :class="{ active: state.tab === 'bridge' }" @click="switchTab('bridge')">灰度迁移</button>
          <button :class="{ active: state.tab === 'logs' }" @click="switchTab('logs')">操作日志</button>
          <button :class="{ active: state.tab === 'infra' }" @click="switchTab('infra')">集群与密钥</button>
        </div>
      </div>
    </div>

    <!-- 灰度迁移 -->
    <div id="sys-body" v-if="state.tab === 'bridge'">
      <div class="card mb14">
        <div class="card-head">
          <span class="card-title"><span v-html="iconSVG('route', 16)"></span>腾讯云 → 自建 灰度迁移进度</span>
          <span class="badge badge-brand no-dot">双轨桥接中</span>
        </div>
        <div class="card-body">
          <div class="between mb14">
            <div>
              <b style="font-size: 22px" class="num">{{ selfPct }}%</b>
              <span class="text2 fs12">用户已切至自建集群</span>
            </div>
            <div class="legend">
              <span class="lg-item"><span class="lg-dot" style="background: #6366f1"></span>自建集群 {{ fmtNum(selfCount) }}</span>
              <span class="lg-item"><span class="lg-dot" style="background: rgba(148, 163, 216, 0.35)"></span>腾讯云 {{ fmtNum(Math.max(0, totalAccounts - selfCount)) }}</span>
            </div>
          </div>
          <div class="route-bar">
            <i :style="{ width: selfPct + '%', background: 'var(--brand-grad)' }"></i>
            <i :style="{ width: 100 - selfPct + '%', background: 'rgba(148,163,216,.3)' }"></i>
          </div>
          <div class="text3 fs12 mt14">
            迁移期消息通过 bridge 层双向防环转发；可按用户维度调整路由（PUT /v1/admin/bridge/routes）。历史数据由 cmd/txmigrate 完成搬迁。
          </div>
        </div>
      </div>
      <div class="table-card">
        <div class="filter-bar">
          <span class="text2 fs12 fw6">用户级路由（自建集群名单 {{ fmtNum(selfCount) }} / 全量 {{ fmtNum(totalAccounts) }}）</span>
          <span class="fb-right">
            <button class="btn btn-ghost btn-sm" id="br-batch" @click="openBatchSwitch">
              <span v-html="iconSVG('swap', 13)"></span>批量切流
            </button>
          </span>
        </div>
        <div class="empty" v-if="bridgeLoading"><b>加载中…</b></div>
        <template v-else-if="routes.length">
          <div class="table-scroll">
            <table class="tbl">
              <thead>
                <tr>
                  <th>用户</th>
                  <th>当前路由</th>
                  <th style="text-align: right">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="r in routes" :key="r.user_id">
                  <td v-html="userCell({ user_id: r.user_id })"></td>
                  <td v-html="r.provider === 'self' ? badge('brand', '自建集群') : badge('info', '腾讯云')"></td>
                  <td>
                    <div class="td-actions">
                      <button class="link-btn" @click="switchRoute(r)">
                        <span v-html="iconSVG('swap', 13)"></span>{{ r.provider === "self" ? "切回腾讯云" : "切到自建" }}
                      </button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="pagination">
            <span class="pg-info">第 {{ bridgePage }} 页{{ bridgeHasMore ? " · 还有更多" : "" }}</span>
            <button :disabled="bridgePage <= 1" @click="bridgePrev" v-html="iconSVG('chevronLeft', 14)"></button>
            <button class="cur">{{ bridgePage }}</button>
            <button :disabled="!bridgeHasMore" @click="bridgeNext" v-html="iconSVG('chevronRight', 14)"></button>
          </div>
        </template>
        <div class="empty" v-else><b>暂无自建路由用户</b><i>使用右上角「批量切流」将用户切入自建集群</i></div>
      </div>
    </div>

    <!-- 操作日志 -->
    <div id="sys-body" v-else-if="state.tab === 'logs'">
      <div class="table-card">
        <div class="filter-bar">
          <span class="fb-search">
            <span v-html="iconSVG('search', 14)"></span>
            <input id="log-q" v-model="logQ" placeholder="搜索操作人 / 动作 / 目标" />
          </span>
          <span class="fb-right text3 fs12">保留 180 天 · 不可篡改</span>
        </div>
        <div class="empty" v-if="logsLoading"><b>加载中…</b></div>
        <template v-else-if="filteredLogs.length">
          <div class="table-scroll">
            <table class="tbl">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>操作人</th>
                  <th>动作</th>
                  <th>目标 / 详情</th>
                  <th>来源 IP</th>
                  <th>耗时</th>
                  <th>结果</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="l in filteredLogs" :key="l.id">
                  <td class="text2 fs12 num" style="white-space: nowrap">{{ fmtTime(l.created_at, true) }}</td>
                  <td>
                    <span v-if="l.operator === 'sys'" v-html="badge('neutral', '系统', true)"></span>
                    <span class="fw6" v-else>{{ l.operator }}</span>
                  </td>
                  <td class="fw6 fs12">{{ l.action }}</td>
                  <td class="text2 fs12">
                    <span class="mono fs11">{{ l.target }}</span>
                    <span v-if="l.detail"> · {{ l.detail }}</span>
                  </td>
                  <td class="log-ip">{{ l.ip || "-" }}</td>
                  <td class="text2 fs12 num">{{ l.latency_ms }}ms</td>
                  <td v-html="logResultBadge(l.result)"></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="pagination">
            <span class="pg-info">第 {{ logsPage }} 页{{ logsHasMore ? " · 还有更多" : "" }}</span>
            <button :disabled="logsPage <= 1" @click="logsPrev" v-html="iconSVG('chevronLeft', 14)"></button>
            <button class="cur">{{ logsPage }}</button>
            <button :disabled="!logsHasMore" @click="logsNext" v-html="iconSVG('chevronRight', 14)"></button>
          </div>
        </template>
        <div class="empty" v-else><b>暂无操作日志</b><i>管理端写操作将自动记录审计</i></div>
      </div>
    </div>

    <!-- 集群与密钥 -->
    <div id="sys-body" v-else>
      <div class="empty" v-if="infraLoading"><b>加载中…</b></div>
      <template v-else>
        <div class="dash-grid-3" v-if="nodes.length">
          <div class="card" v-for="n in nodes" :key="n.node_id">
            <div class="card-head">
              <span class="card-title">
                <span v-html="iconSVG('server', 16)"></span>{{ n.node_id }}<span class="sub">{{ n.region_id || "默认区域" }}</span>
              </span>
              <span v-html="badge(n.role === 'im' ? 'brand' : 'neutral', n.role, true)"></span>
            </div>
            <div class="card-body">
              <div class="mini-kv"><span class="k">内存占用</span><span class="v num">{{ memMB(n.mem_bytes) }}</span></div>
              <div class="mini-kv"><span class="k">Goroutine</span><span class="v num">{{ fmtNum(n.goroutines) }}</span></div>
              <div class="mini-kv"><span class="k">长连接数</span><span class="v num">{{ fmtNum(n.connections) }}</span></div>
              <div class="mini-kv"><span class="k">运行时长</span><span class="v num c-success">{{ uptimeOf(n.started_at) }}</span></div>
              <div class="mini-kv"><span class="k">最近上报</span><span class="v num">{{ timeAgo(n.updated_at) }}</span></div>
            </div>
          </div>
        </div>
        <div class="card" v-else>
          <div class="card-body">
            <div class="empty"><b>暂无节点上报</b><i>im / conn / worker 进程启动后周期上报 runtime 指标</i></div>
          </div>
        </div>
        <div class="card mt14">
          <div class="card-head">
            <span class="card-title"><span v-html="iconSVG('key', 16)"></span>AdminSig 密钥<span class="sub">管理接口签名防重放</span></span>
            <button class="btn btn-ghost btn-sm" id="key-rotate" @click="rotateKey">
              <span v-html="iconSVG('refresh', 13)"></span>轮换密钥
            </button>
          </div>
          <div class="card-body" style="padding-top: 6px">
            <table class="tbl" v-if="keys.length">
              <thead>
                <tr>
                  <th>Key ID</th>
                  <th>密钥指纹</th>
                  <th>来源</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="k in keys" :key="k.key_id">
                  <td class="mono">{{ k.key_id }}</td>
                  <td class="mono text2">{{ k.fingerprint }}</td>
                  <td v-html="badge('info', k.source, true)"></td>
                  <td v-html="badge('success', '启用', true)"></td>
                </tr>
              </tbody>
            </table>
            <div class="empty" v-else><b>未配置密钥</b></div>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>
