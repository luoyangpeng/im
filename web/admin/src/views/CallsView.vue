<!--
  音视频通话页：统计卡 + 类型/质量筛选 + 通话详单（游标分页）。
  1:1 还原设计稿 calls.js；数据源 /v1/admin/calls + /calls/stats。
-->
<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";

import { iconSVG } from "@/icons";
import { badge, emptyHTML } from "@/ui/dom";
import { toast } from "@/ui/toast";
import { fmtDur, fmtNum, fmtTime } from "@/utils/format";
import { getCallStats, listCalls, type CallItem, type CallStats } from "@/api/admin";

const state = reactive({ q: "", type: "all", quality: "all" });
const rows = ref<CallItem[]>([]);
const loading = ref(false);
const page = ref(1);
const cursors = ref<string[]>([""]);
const hasMore = ref(false);
const stats = ref<CallStats | null>(null);

/** endReasonText 挂断原因中文化。 */
function endReasonText(r: string): string {
  switch (r) {
    case "hangup":
      return "正常挂断";
    case "reject":
      return "对方拒接";
    case "timeout":
      return "超时未接听";
    case "cancel":
      return "主叫取消";
    case "failed":
      return "网络异常中断";
    case "busy":
      return "对方忙";
    default:
      return r || "-";
  }
}

/** qualityOf 由挂断原因派生通话质量。 */
function qualityOf(c: CallItem): "良好" | "一般" | "未接通" {
  if (c.end_reason === "hangup") return "良好";
  if (c.end_reason === "failed") return "一般";
  return "未接通";
}

function qualityBadge(q: string): string {
  return q === "良好"
    ? badge("success", "良好", true)
    : q === "一般"
      ? badge("warning", "一般", true)
      : badge("neutral", "未接通", true);
}

const filtered = computed(() =>
  rows.value.filter((c) => {
    if (state.quality !== "all" && qualityOf(c) !== state.quality) return false;
    return true;
  }),
);

async function loadPage(p: number) {
  loading.value = true;
  try {
    const res = await listCalls(state.type, state.q, cursors.value[p - 1] || "", 9);
    if (res.code !== 0) {
      toast(res.msg || "加载通话记录失败", "error");
      return;
    }
    rows.value = res.data?.calls || [];
    hasMore.value = !!res.data?.has_more;
    page.value = p;
  } catch (e) {
    toast("加载通话记录失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    loading.value = false;
  }
}

function reload() {
  cursors.value = [""];
  loadPage(1);
}

function nextPage() {
  if (!hasMore.value || !rows.value.length) return;
  cursors.value[page.value] = rows.value[rows.value.length - 1].call_id;
  loadPage(page.value + 1);
}

function prevPage() {
  if (page.value > 1) loadPage(page.value - 1);
}

let qTimer: ReturnType<typeof setTimeout> | undefined;
function onQInput(v: string) {
  if (qTimer) clearTimeout(qTimer);
  qTimer = setTimeout(() => {
    state.q = v.trim();
    reload();
  }, 220);
}

const cards = computed(() => {
  const s = stats.value;
  return [
    {
      label: "今日通话",
      icon: "phone",
      bg: "linear-gradient(135deg,#6366F1,#8B5CF6)",
      value: fmtNum(s?.total ?? 0),
      foot: "当日发起",
    },
    {
      label: "接通率",
      icon: "checkCircle",
      bg: "linear-gradient(135deg,#10B981,#34D399)",
      value: (s ? s.connect_rate.toFixed(1) : "0") + "%",
      foot: "目标 ≥ 85%",
    },
    {
      label: "平均通话时长",
      icon: "clock",
      bg: "linear-gradient(135deg,#0EA5E9,#22D3EE)",
      value: fmtDur(Math.round(s?.avg_duration_sec ?? 0)),
      foot: "已接通通话",
    },
    {
      label: "异常中断",
      icon: "alert",
      bg: "linear-gradient(135deg,#EF4444,#F87171)",
      value: fmtNum(s?.failed ?? 0),
      foot: "网络原因",
    },
  ];
});

onMounted(() => {
  loadPage(1);
  getCallStats(1)
    .then((res) => {
      if (res.code === 0) stats.value = res.data || null;
    })
    .catch(() => {});
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>音视频通话</h1>
        <p>单聊音视频通话记录与质量监控（信令由 avsignal 模块承载）</p>
      </div>
      <div class="page-actions">
        <button class="btn btn-ghost" id="c-export" @click="toast('通话记录导出能力待建设', 'info')">
          <span v-html="iconSVG('download', 15)"></span>导出记录
        </button>
      </div>
    </div>
    <div class="stat-grid">
      <div class="stat-card" v-for="c in cards" :key="c.label">
        <div class="sc-top">
          <span class="sc-label">{{ c.label }}</span>
          <span class="sc-icon" :style="{ background: c.bg }" v-html="iconSVG(c.icon, 17)"></span>
        </div>
        <div class="sc-value">{{ c.value }}</div>
        <div class="sc-foot"><span>{{ c.foot }}</span></div>
      </div>
    </div>
    <div class="table-card">
      <div class="filter-bar">
        <span class="fb-search">
          <span v-html="iconSVG('search', 14)"></span>
          <input id="c-q" placeholder="搜索通话 ID / 主被叫" :value="state.q" @input="onQInput(($event.target as HTMLInputElement).value)" />
        </span>
        <select class="fb-select" id="c-type" v-model="state.type" @change="reload">
          <option value="all">全部类型</option>
          <option value="audio">语音通话</option>
          <option value="video">视频通话</option>
        </select>
        <select class="fb-select" id="c-quality" v-model="state.quality">
          <option value="all">全部质量</option>
          <option value="良好">良好</option>
          <option value="一般">一般</option>
          <option value="未接通">未接通</option>
        </select>
        <span class="fb-right text3 fs12">记录保留 30 天</span>
      </div>
      <div id="call-table-box">
        <div class="empty" v-if="loading"><b>加载中…</b></div>
        <template v-else-if="filtered.length">
          <div class="table-scroll">
            <table class="tbl">
              <thead>
                <tr>
                  <th>通话 ID</th>
                  <th>类型</th>
                  <th>主叫 → 被叫</th>
                  <th>发起时间</th>
                  <th class="num">时长</th>
                  <th>挂断原因</th>
                  <th>质量</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in filtered" :key="c.call_id">
                  <td class="mono">{{ c.call_id }}</td>
                  <td>
                    <span class="msg-type" v-if="c.media_type === 'video'">
                      <span v-html="iconSVG('video', 13)"></span>视频
                    </span>
                    <span class="msg-type" v-else>
                      <span v-html="iconSVG('mic', 13)"></span>语音
                    </span>
                  </td>
                  <td>
                    <div class="fs12">
                      <b>{{ c.caller_id }}</b> <span class="text3">→</span> <b>{{ c.callees?.[0] || "-" }}</b>
                    </div>
                    <div class="td-sub mono">{{ c.caller_id }} → {{ (c.callees || []).join(",") }}</div>
                  </td>
                  <td class="text2 fs12 num">{{ fmtTime(c.created_at) }}</td>
                  <td class="num fw6">{{ c.duration_sec ? fmtDur(c.duration_sec) : "-" }}</td>
                  <td class="text2 fs12">{{ endReasonText(c.end_reason) }}</td>
                  <td v-html="qualityBadge(qualityOf(c))"></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="pagination">
            <span class="pg-info">第 {{ page }} 页{{ hasMore ? " · 还有更多" : "" }}</span>
            <button :disabled="page <= 1" @click="prevPage" v-html="iconSVG('chevronLeft', 14)"></button>
            <button class="cur">{{ page }}</button>
            <button :disabled="!hasMore" @click="nextPage" v-html="iconSVG('chevronRight', 14)"></button>
          </div>
        </template>
        <div class="empty" v-else v-html="emptyHTML('未查询到通话记录')"></div>
      </div>
    </div>
  </div>
</template>
