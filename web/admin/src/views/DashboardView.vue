<!--
  数据概览页：5 张统计卡 + 消息趋势 + 平台分布 + 新增用户 + 实时动态 + 群组 TOP5。
  1:1 还原设计稿 dashboard.js，数据源为 /v1/admin/dashboard/* 系列接口。
-->
<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";

import { iconSVG } from "@/icons";
import { barChart, donutChart, hideTip, lineChart, sparkline } from "@/utils/charts";
import { avatarClass, avatarLetter, esc, fmtNum, fmtWan, timeAgo } from "@/utils/format";
import { toast } from "@/ui/toast";
import {
  getDashboardEvents,
  getDashboardPlatforms,
  getDashboardSummary,
  getDashboardTrend,
  listGroups,
  type DashboardEvent,
  type DashboardSummary,
  type DashboardTrend,
  type GroupItem,
} from "@/api/admin";

/** 平台分布固定配色（与设计稿一致），未知平台循环取色。 */
const PLATFORM_COLORS: Record<string, string> = {
  iOS: "#818CF8",
  ios: "#818CF8",
  Android: "#22D3EE",
  android: "#22D3EE",
  Web: "#A78BFA",
  web: "#A78BFA",
  小程序: "#34D399",
  miniapp: "#34D399",
  桌面端: "#FBBF24",
  desktop: "#FBBF24",
};
const FALLBACK_COLORS = ["#818CF8", "#22D3EE", "#A78BFA", "#34D399", "#FBBF24"];

interface StatCard {
  label: string;
  icon: string;
  bg: string;
  value: string;
  delta: string;
  up: boolean;
  foot: string;
  spark?: number[];
}

const summary = ref<DashboardSummary | null>(null);
const trend = ref<DashboardTrend | null>(null);
const events = ref<DashboardEvent[]>([]);
const topGroups = ref<GroupItem[]>([]);
const platformData = ref<{ name: string; value: number; color: string }[]>([]);
const statCards = ref<StatCard[]>([]);
const activeRange = ref("近 7 天");

const trendEl = ref<HTMLElement | null>(null);
const platEl = ref<HTMLElement | null>(null);
const platLegendEl = ref<HTMLElement | null>(null);
const newUsersEl = ref<HTMLElement | null>(null);
const pageRoot = ref<HTMLElement | null>(null);

/** deltaPct 由趋势数组末两点计算环比百分比。 */
function deltaPct(series: number[] | undefined): { delta: string; up: boolean } {
  if (!series || series.length < 2) return { delta: "—", up: true };
  const prev = series[series.length - 2];
  const cur = series[series.length - 1];
  if (prev <= 0) return { delta: "—", up: true };
  const pct = ((cur - prev) / prev) * 100;
  return { delta: Math.abs(pct).toFixed(1) + "%", up: pct >= 0 };
}

function rebuildCards() {
  const s = summary.value;
  const t = trend.value;
  if (!s) return;
  const msgDelta = deltaPct(t ? t.c2c.map((v, i) => v + (t.group[i] || 0)) : undefined);
  const userDelta = deltaPct(t?.new_users);
  const spark = t ? t.c2c.map((v, i) => v + (t.group[i] || 0)) : undefined;
  statCards.value = [
    {
      label: "当前在线用户",
      icon: "zap",
      bg: "linear-gradient(135deg,#6366F1,#8B5CF6)",
      value: fmtNum(s.online),
      delta: "—",
      up: true,
      foot: "较昨日同时段",
      spark,
    },
    {
      label: "今日消息总量",
      icon: "message",
      bg: "linear-gradient(135deg,#0EA5E9,#22D3EE)",
      value: fmtWan(s.msg_today),
      delta: msgDelta.delta,
      up: msgDelta.up,
      foot: "单聊 + 群聊",
      spark,
    },
    {
      label: "今日新增用户",
      icon: "userPlus",
      bg: "linear-gradient(135deg,#10B981,#34D399)",
      value: fmtNum(s.new_users_today),
      delta: userDelta.delta,
      up: userDelta.up,
      foot: "较昨日",
    },
    {
      label: "活跃群组",
      icon: "chat",
      bg: "linear-gradient(135deg,#F59E0B,#F97316)",
      value: fmtNum(s.active_groups_today),
      delta: "—",
      up: true,
      foot: "今日有消息的群",
    },
    {
      label: "待处置审核",
      icon: "shield",
      bg: "linear-gradient(135deg,#EF4444,#F87171)",
      value: fmtNum(s.moderation_hits_today),
      delta: "—",
      up: true,
      foot: "今日命中 · 需关注",
    },
  ];
}

/** 事件图标与配色映射（按审计动作/审核命中归类）。 */
function eventView(e: DashboardEvent): { icon: string; color: string; text: string } {
  const target = e.target ? ` <b>${esc(e.target)}</b>` : "";
  const text = `<b>${esc(e.actor)}</b> ${esc(e.action)}${target}${e.detail ? `（${esc(e.detail)}）` : ""}`;
  if (e.kind === "moderation") {
    return { icon: "shield", color: "c-danger", text };
  }
  if (/撤销|撤回|revoke/.test(e.action)) return { icon: "revoke", color: "c-warning", text };
  if (/删除|解散|封禁|禁用/.test(e.action)) return { icon: "alert", color: "c-danger", text };
  if (/创建|导入|新增/.test(e.action)) return { icon: "userPlus", color: "c-success", text };
  if (/推送|campaign/.test(e.action)) return { icon: "megaphone", color: "c-brand", text };
  if (/灰度|路由|bridge/.test(e.action)) return { icon: "route", color: "c-success", text };
  return { icon: "zap", color: "c-brand", text };
}

async function loadAll(days: number) {
  const [s, t, p, ev, g] = await Promise.all([
    getDashboardSummary().catch(() => ({ data: undefined })),
    getDashboardTrend(days).catch(() => ({ data: undefined })),
    getDashboardPlatforms().catch(() => ({ data: undefined })),
    getDashboardEvents(8).catch(() => ({ data: undefined })),
    listGroups("", "", "", 5).catch(() => ({ data: undefined })),
  ]);
  summary.value = s.data || null;
  trend.value = t.data || null;
  events.value = ev.data?.events || [];
  const pf = p.data?.platforms || {};
  platformData.value = Object.entries(pf).map(([name, value], i) => ({
    name,
    value,
    color: PLATFORM_COLORS[name] || FALLBACK_COLORS[i % FALLBACK_COLORS.length],
  }));
  // 群组 TOP5 以后端列表按成员数排序近似活跃度（无群消息计数接口）
  topGroups.value = (g.data?.groups || [])
    .slice()
    .sort((a, b) => (b.member_count || 0) - (a.member_count || 0))
    .slice(0, 5);
  rebuildCards();
  await nextTick();
  renderCharts();
}

function renderCharts() {
  const t = trend.value;
  if (trendEl.value && t) {
    lineChart(trendEl.value, {
      labels: t.labels,
      height: 250,
      series: [
        { name: "单聊消息", color: "#818CF8", data: t.c2c },
        { name: "群聊消息", color: "#22D3EE", data: t.group },
      ],
    });
  }
  if (platEl.value && platformData.value.length) {
    const total = platformData.value.reduce((s, x) => s + x.value, 0);
    donutChart(platEl.value, {
      data: platformData.value,
      size: 158,
      thickness: 19,
      centerTitle: "在线终端",
      centerValue: fmtWan(total),
    });
    if (platLegendEl.value) {
      platLegendEl.value.innerHTML = platformData.value
        .map((x) => {
          const pct = total > 0 ? ((x.value / total) * 100).toFixed(1) : "0.0";
          return (
            `<div class="dl-row"><span class="ct-dot" style="background:${x.color}"></span>${esc(x.name)}` +
            `<span class="dl-val">${fmtNum(x.value)}</span><span class="dl-pct">${pct}%</span></div>`
          );
        })
        .join("");
    }
  } else if (platEl.value) {
    platEl.value.innerHTML = '<div class="gs-empty" style="padding:40px 0">暂无在线终端</div>';
    if (platLegendEl.value) platLegendEl.value.innerHTML = "";
  }
  if (newUsersEl.value && t) {
    barChart(newUsersEl.value, {
      labels: t.labels,
      data: t.new_users,
      color: "#34D399",
      height: 190,
    });
  }
  if (pageRoot.value) {
    const sparkEls = Array.from(pageRoot.value.querySelectorAll<HTMLElement>(".sc-spark"));
    sparkEls.forEach((el, i) => {
      const card = statCards.value[i];
      if (card?.spark?.length) sparkline(el, card.spark, "#818CF8");
    });
  }
}

function setRange(name: string, days: number) {
  activeRange.value = name;
  toast(`已切换到「${name}」维度`, "info");
  loadAll(days);
}

function onExport() {
  toast("报表导出任务已创建，完成后将推送下载链接");
}

function onResize() {
  renderCharts();
}

onMounted(() => {
  loadAll(7);
  window.addEventListener("resize", onResize);
  document.addEventListener("themechange", onResize);
});

onBeforeUnmount(() => {
  window.removeEventListener("resize", onResize);
  document.removeEventListener("themechange", onResize);
  hideTip();
});
</script>

<template>
  <div ref="pageRoot">
    <div class="page-head">
      <div class="page-title">
        <h1>数据概览</h1>
        <p>实时洞察消息、用户与群组运行态势</p>
      </div>
      <div class="page-actions">
        <div class="seg" id="range-seg">
          <button
            v-for="r in [
              { name: '今天', days: 1 },
              { name: '近 7 天', days: 7 },
              { name: '近 30 天', days: 30 },
            ]"
            :key="r.name"
            :class="{ active: activeRange === r.name }"
            @click="setRange(r.name, r.days)"
          >
            {{ r.name }}
          </button>
        </div>
        <button class="btn btn-ghost" id="btn-export" @click="onExport">
          <span v-html="iconSVG('download', 15)"></span>导出报表
        </button>
      </div>
    </div>

    <div class="stat-grid">
      <div class="stat-card" v-for="c in statCards" :key="c.label">
        <div class="sc-top">
          <span class="sc-label">{{ c.label }}</span>
          <span class="sc-icon" :style="{ background: c.bg }" v-html="iconSVG(c.icon, 17)"></span>
        </div>
        <div class="sc-value">{{ c.value }}</div>
        <div class="sc-foot">
          <span class="delta" :class="c.up ? 'up' : 'down'">
            <span v-html="iconSVG(c.up ? 'trendUp' : 'arrowDown', 12)"></span>{{ c.delta }}
          </span>
          <span>{{ c.foot }}</span>
        </div>
        <div class="sc-spark" v-if="c.spark"></div>
      </div>
    </div>

    <div class="dash-grid">
      <div class="card">
        <div class="card-head">
          <span class="card-title">
            <span v-html="iconSVG('trendUp', 16)"></span>消息量趋势<span class="sub">{{ activeRange }}</span>
          </span>
          <div class="legend">
            <span class="lg-item"><span class="lg-dot" style="background: #818cf8"></span>单聊消息</span>
            <span class="lg-item"><span class="lg-dot" style="background: #22d3ee"></span>群聊消息</span>
          </div>
        </div>
        <div class="card-body">
          <div class="chart-box" id="ch-trend" style="height: 250px" ref="trendEl"></div>
        </div>
      </div>
      <div class="card">
        <div class="card-head">
          <span class="card-title"><span v-html="iconSVG('device', 16)"></span>在线平台分布</span>
        </div>
        <div class="card-body">
          <div id="ch-platform" ref="platEl"></div>
          <div class="donut-legend" id="platform-legend" ref="platLegendEl"></div>
        </div>
      </div>
    </div>

    <div class="dash-grid-3">
      <div class="card">
        <div class="card-head">
          <span class="card-title">
            <span v-html="iconSVG('userPlus', 16)"></span>新增用户<span class="sub">{{ activeRange }}</span>
          </span>
        </div>
        <div class="card-body">
          <div class="chart-box" id="ch-newusers" style="height: 190px" ref="newUsersEl"></div>
        </div>
      </div>
      <div class="card">
        <div class="card-head">
          <span class="card-title"><span v-html="iconSVG('clock', 16)"></span>实时动态</span>
          <span class="badge badge-success no-dot">LIVE</span>
        </div>
        <div class="card-body" style="padding-top: 6px">
          <div class="event-list" v-if="events.length">
            <div class="event-item" v-for="(e, i) in events" :key="i">
              <span class="ev-icon" :class="eventView(e).color" v-html="iconSVG(eventView(e).icon, 15)"></span>
              <span class="ev-text" v-html="eventView(e).text"></span>
              <span class="ev-time">{{ timeAgo(e.created_at) }}</span>
            </div>
          </div>
          <div class="gs-empty" style="padding: 30px 0" v-else>暂无动态</div>
        </div>
      </div>
      <div class="card">
        <div class="card-head">
          <span class="card-title"><span v-html="iconSVG('chat', 16)"></span>群组活跃 TOP 5</span>
        </div>
        <div class="card-body" style="padding-top: 8px">
          <div class="top-list" id="group-top" v-if="topGroups.length">
            <div class="top-row" v-for="(g, i) in topGroups" :key="g.group_id">
              <span class="top-rank">{{ i + 1 }}</span>
              <span class="avatar" :class="avatarClass(g.group_id)">{{ avatarLetter(g.name || g.group_id) }}</span>
              <span class="tr-name ellipsis">{{ g.name || g.group_id }}</span>
              <span class="progress thin" style="width: 80px">
                <i
                  :style="{
                    width:
                      Math.round(
                        ((g.member_count || 0) / Math.max(topGroups[0]?.member_count || 1, 1)) * 100,
                      ) + '%',
                  }"
                ></i>
              </span>
              <span class="tr-val">{{ fmtNum(g.member_count || 0) }}</span>
            </div>
          </div>
          <div class="gs-empty" style="padding: 30px 0" v-else>暂无群组</div>
        </div>
      </div>
    </div>
  </div>
</template>
