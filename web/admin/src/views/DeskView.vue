<!--
  客服中心页：会话看板（排队/服务中/已结束）+ 机器人配置（知识库 / 状态 / 转人工策略）。
  1:1 还原设计稿 desk.js；数据源 /v1/desk/*（信封 body）。
  说明：会话聊天记录、命中率/解决率统计、转人工触发条件暂无后端读接口，对应区块占位。
-->
<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";

import { iconSVG } from "@/icons";
import { avatarHTML, badge, descGrid } from "@/ui/dom";
import { openDrawer } from "@/ui/drawer";
import { openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtTime, timeAgo } from "@/utils/format";
import {
  deskFetch,
  listDeskBots,
  listDeskKnowledge,
  listDeskSessions,
  upsertDeskBot,
  upsertDeskKnowledge,
  type DeskBot,
  type DeskSession,
} from "@/api/desk";

const state = reactive({ tab: "board" as "board" | "bot" });

/* ---------------- 会话看板 ---------------- */

const sessions = ref<DeskSession[]>([]);
const loading = ref(false);

/** COLS 看板三列：state → 展示名/颜色。 */
const COLS = [
  { key: "queuing", name: "排队中", color: "warning" },
  { key: "serving", name: "服务中", color: "success" },
  { key: "closed", name: "已结束", color: "neutral" },
] as const;

/** colOf 会话状态归并到看板列。 */
function colOf(s: DeskSession): "queuing" | "serving" | "closed" {
  if (s.state === "closed") return "closed";
  if (s.state === "queuing" || s.state === "created") return "queuing";
  return "serving"; // bot_serving / agent_serving
}

const servingCnt = computed(() => sessions.value.filter((s) => s.state === "agent_serving").length);
const queuedCnt = computed(() => sessions.value.filter((s) => colOf(s) === "queuing").length);
const closedCnt = computed(() => sessions.value.filter((s) => s.state === "closed").length);
const botCnt = computed(() => sessions.value.filter((s) => s.state === "bot_serving").length);

function colSessions(key: string): DeskSession[] {
  return sessions.value.filter((s) => colOf(s) === key);
}

async function loadSessions() {
  loading.value = true;
  try {
    const res = await listDeskSessions({}, 100);
    if (res.code === 0) {
      sessions.value = res.body?.sessions || [];
    } else {
      toast(res.msg || "加载会话失败", "error");
    }
  } catch (e) {
    toast("加载会话失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    loading.value = false;
  }
}

function stateBadge(s: DeskSession): string {
  switch (s.state) {
    case "queuing":
    case "created":
      return badge("warning", "排队中", true);
    case "agent_serving":
      return badge("success", "人工服务中", true);
    case "bot_serving":
      return badge("cyan", "机器人服务中", true);
    default:
      return badge("neutral", "已结束", true);
  }
}

function starHTML(n?: number): string {
  if (!n) return '<span class="text3 fs11">未评价</span>';
  let s = "";
  for (let i = 0; i < 5; i++) s += i < n ? "★" : "☆";
  return `<span class="rating-stars">${s}</span>`;
}

/* 会话详情抽屉 */
function openSession(s: DeskSession) {
  // TODO(S17): 客服会话聊天记录无后端读接口，展示会话元信息
  const body =
    '<div class="sec-title">会话信息</div>' +
    descGrid([
      ["会话 ID", `<span class="mono">${esc(s.session_id)}</span>`],
      ["用户", esc(s.user_id)],
      ["渠道", esc(s.channel || "-")],
      ["技能组", esc(s.skill_group_id || "-")],
      ["当前状态", stateBadge(s)],
      ["客服", esc(s.agent_id || "未分配")],
      ["机器人", esc(s.bot_id || "-")],
      ["IM 会话对端", `<span class="mono">${esc(s.im_peer_id || "-")}</span>`],
      ["创建时间", fmtTime(s.created_at, true)],
      ["最近更新", timeAgo(s.updated_at)],
      ["用户评价", starHTML(s.rate_score)],
    ]) +
    '<div class="sec-title">聊天记录</div>' +
    '<div class="text3 fs12" style="padding:8px 2px">会话消息记录读取能力待后端建设，可前往「消息管理」按双方 ID 查询漫游。</div>';

  openDrawer({
    title: "客服会话 " + esc(s.session_id),
    sub: `用户 ${esc(s.user_id)} · 渠道 ${esc(s.channel || "-")}`,
    body,
    foot:
      s.state !== "closed"
        ? `<button class="btn btn-ghost" id="ds-transfer">${iconSVG("swap", 15)}转接客服</button>`
        : `<button class="btn btn-ghost" id="ds-export">${iconSVG("download", 15)}导出会话记录</button>`,
    onMount(wrap) {
      const t = wrap.querySelector("#ds-transfer") as HTMLButtonElement | null;
      if (t)
        t.onclick = () => {
          openModal({
            title: "转接客服",
            icon: "swap",
            iconType: "brand",
            body:
              '<div class="field"><label>目标客服 agent_id<span class="req">*</span></label>' +
              '<input class="input" id="tf-agent" placeholder="agent_01"></div>',
            actions: [
              { text: "取消", onClick: (c) => c() },
              {
                text: "确认转接",
                type: "btn-primary",
                icon: "swap",
                onClick: async (c) => {
                  const agent = (document.getElementById("tf-agent") as HTMLInputElement)?.value.trim() || "";
                  if (!agent) {
                    toast("请填写客服 ID", "error");
                    return;
                  }
                  const res = await deskFetch("POST", `/v1/desk/sessions/${encodeURIComponent(s.session_id)}/assign`, {
                    body: { agent_id: agent },
                  });
                  if (res.code === 0) {
                    c();
                    toast(`会话已转接给 ${agent}`);
                    loadSessions();
                  } else {
                    toast(res.msg || "转接失败", "error");
                  }
                },
              },
            ],
          });
        };
      const e = wrap.querySelector("#ds-export") as HTMLButtonElement | null;
      if (e) e.onclick = () => toast("会话记录导出能力待建设", "info");
    },
  });
}

/* ---------------- 机器人配置 ---------------- */

const bot = ref<DeskBot | null>(null);
const botLoading = ref(false);
const knowledgeCnt = ref(0);

async function loadBot() {
  botLoading.value = true;
  try {
    const res = await listDeskBots();
    if (res.code === 0) {
      bot.value = res.body?.bots?.[0] || null;
      if (bot.value) {
        const k = await listDeskKnowledge(bot.value.bot_id).catch(() => undefined);
        if (k?.code === 0) knowledgeCnt.value = k.body?.docs?.length || 0;
      }
    } else {
      toast(res.msg || "加载机器人配置失败", "error");
    }
  } catch (e) {
    toast("加载机器人配置失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    botLoading.value = false;
  }
}

async function toggleBot() {
  const b = bot.value;
  if (!b) return;
  const next = !b.enabled;
  const res = await upsertDeskBot({ ...b, enabled: next });
  if (res.code === 0) {
    b.enabled = next;
    toast(`客服机器人已${next ? "上线" : "下线"}`, next ? "success" : "warn");
  } else {
    toast(res.msg || "操作失败", "error");
  }
}

function openAddFAQ() {
  const b = bot.value;
  if (!b) {
    toast("暂无机器人，请先在服务端创建 desk bot", "warn");
    return;
  }
  openModal({
    title: "新增知识问答",
    icon: "plus",
    iconType: "brand",
    body:
      '<div class="field"><label>问题（关键词，英文逗号分隔）<span class="req">*</span></label><input class="input" id="faq-q" placeholder="漫游不到,消息丢失"></div>' +
      '<div class="field"><label>标准答案<span class="req">*</span></label><textarea class="textarea" id="faq-a" placeholder="机器人回复内容"></textarea></div>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "保存",
        type: "btn-primary",
        icon: "check",
        onClick: async (c) => {
          const q = (document.getElementById("faq-q") as HTMLInputElement)?.value.trim() || "";
          const a = (document.getElementById("faq-a") as HTMLTextAreaElement)?.value.trim() || "";
          if (!q || !a) {
            toast("请填写完整问答", "error");
            return;
          }
          const keywords = q.split(",").map((s) => s.trim()).filter(Boolean);
          const res = await upsertDeskKnowledge({
            bot_id: b.bot_id,
            title: keywords[0] || q,
            keywords,
            content: a,
          });
          if (res.code === 0) {
            c();
            toast("知识库已更新并热生效");
            await loadBot();
          } else {
            toast(res.msg || "保存失败", "error");
          }
        },
      },
    ],
  });
}

function switchTab(tab: "board" | "bot") {
  state.tab = tab;
  if (tab === "bot" && !bot.value) loadBot();
}

const statCards = computed(() => [
  {
    label: "服务中会话",
    icon: "headset",
    bg: "linear-gradient(135deg,#10B981,#34D399)",
    value: String(servingCnt.value),
    foot: "人工接待中",
  },
  {
    label: "排队中",
    icon: "clock",
    bg: "linear-gradient(135deg,#F59E0B,#F97316)",
    value: String(queuedCnt.value),
    foot: "等待客服接入",
  },
  {
    label: "已完成会话",
    icon: "checkCircle",
    bg: "linear-gradient(135deg,#6366F1,#8B5CF6)",
    value: String(closedCnt.value),
    foot: "累计已结束",
  },
  {
    label: "机器人服务中",
    icon: "robot",
    bg: "linear-gradient(135deg,#0EA5E9,#22D3EE)",
    value: String(botCnt.value),
    foot: "Bot 自动接待",
  },
]);

onMounted(() => {
  loadSessions();
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>客服中心</h1>
        <p>在线客服会话监控与智能机器人协同（desk / desk_bot 模块）</p>
      </div>
      <div class="page-actions">
        <div class="seg" id="desk-seg">
          <button :class="{ active: state.tab === 'board' }" @click="switchTab('board')">会话看板</button>
          <button :class="{ active: state.tab === 'bot' }" @click="switchTab('bot')">机器人配置</button>
        </div>
      </div>
    </div>
    <div class="stat-grid">
      <div class="stat-card" v-for="c in statCards" :key="c.label">
        <div class="sc-top">
          <span class="sc-label">{{ c.label }}</span>
          <span class="sc-icon" :style="{ background: c.bg }" v-html="iconSVG(c.icon, 17)"></span>
        </div>
        <div class="sc-value">{{ c.value }}</div>
        <div class="sc-foot"><span class="text3">{{ c.foot }}</span></div>
      </div>
    </div>

    <!-- 会话看板 -->
    <div id="desk-body" v-if="state.tab === 'board'">
      <div class="empty" v-if="loading"><b>加载中…</b></div>
      <div class="desk-board" v-else>
        <div class="desk-col" v-for="col in COLS" :key="col.key">
          <div class="desk-col-head">
            <span class="badge no-dot" :class="'badge-' + col.color">{{ col.name }}</span>
            <span class="cnt">{{ colSessions(col.key).length }}</span>
          </div>
          <div class="desk-col-body">
            <template v-if="colSessions(col.key).length">
              <div class="desk-card" v-for="s in colSessions(col.key)" :key="s.session_id" @click="openSession(s)">
                <div class="dc-top">
                  <span v-html="avatarHTML(s.user_id, { seed: s.user_id })"></span>
                  <div style="flex: 1; min-width: 0">
                    <div class="fw6 fs12 ellipsis">{{ s.user_id }}</div>
                    <div class="fs11 text3 mono">{{ s.session_id }}</div>
                  </div>
                  <span v-html="stateBadge(s)"></span>
                </div>
                <div class="dc-topic">{{ s.channel || "在线咨询" }}</div>
                <div class="dc-meta">
                  <span>{{ s.agent_id || s.bot_id || "未分配" }}</span>
                  <span>{{ timeAgo(s.created_at) }}</span>
                  <span class="c-warning" v-if="s.queue_pos">第 {{ s.queue_pos }} 位</span>
                  <span v-html="starHTML(s.rate_score)" v-if="s.state === 'closed'"></span>
                </div>
              </div>
            </template>
            <div class="empty" style="padding: 26px" v-else><i>暂无会话</i></div>
          </div>
        </div>
      </div>
    </div>

    <!-- 机器人配置 -->
    <div id="desk-body" v-else>
      <div class="empty" v-if="botLoading"><b>加载中…</b></div>
      <div class="dash-grid" v-else-if="bot">
        <div class="card">
          <div class="card-head">
            <span class="card-title"><span v-html="iconSVG('robot', 16)"></span>机器人知识库</span>
            <button class="btn btn-primary btn-sm" id="bot-add-faq" @click="openAddFAQ">
              <span v-html="iconSVG('plus', 13)"></span>新增问答
            </button>
          </div>
          <div class="card-body" style="padding-top: 6px">
            <table class="tbl" v-if="bot.faq?.length">
              <thead>
                <tr>
                  <th>问题</th>
                  <th>答案</th>
                  <th style="text-align: right">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(f, i) in bot.faq" :key="i">
                  <td class="fw6 fs12">{{ (f.keywords || []).join(" / ") }}</td>
                  <td class="text2 fs12 msg-preview ellipsis" style="max-width: 280px" :title="f.answer">
                    {{ f.answer }}
                  </td>
                  <td>
                    <div class="td-actions">
                      <button class="link-btn" @click="toast('FAQ 编辑请通过 POST /v1/desk/bots 全量更新', 'info')">编辑</button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
            <div class="empty" v-else><b>知识库为空</b><i>点击右上角新增问答</i></div>
          </div>
        </div>
        <div>
          <div class="card">
            <div class="card-head">
              <span class="card-title"><span v-html="iconSVG('zap', 16)"></span>机器人状态</span>
            </div>
            <div class="card-body">
              <div class="switch-row">
                <div class="sr-meta">
                  <b>启用智能客服机器人</b>
                  <i>命中知识库直接回复，未命中转人工</i>
                </div>
                <span class="switch" :class="{ on: bot.enabled }" id="bot-switch" @click="toggleBot"></span>
              </div>
              <div class="mini-kv"><span class="k">FAQ 条目</span><span class="v c-brand">{{ bot.faq?.length || 0 }}</span></div>
              <div class="mini-kv"><span class="k">知识库文档</span><span class="v c-brand">{{ knowledgeCnt }}</span></div>
              <div class="mini-kv"><span class="k">LLM 日配额</span><span class="v num">{{ bot.llm_quota_daily || "未配置" }}</span></div>
              <div class="mini-kv"><span class="k">最近更新</span><span class="v num">{{ timeAgo(bot.updated_at) }}</span></div>
            </div>
          </div>
          <div class="card mt14">
            <div class="card-head">
              <span class="card-title"><span v-html="iconSVG('settings', 16)"></span>转人工策略</span>
            </div>
            <div class="card-body">
              <!-- TODO(S17): 转人工触发条件为 bot.transfer_rules 结构，暂无管理端编辑接口，静态展示 -->
              <div class="field">
                <label>自动转人工触发条件</label>
                <select class="select" disabled>
                  <option>连续未命中知识库（服务端策略）</option>
                </select>
              </div>
              <div class="field">
                <label>排队超时提醒</label>
                <select class="select" disabled>
                  <option>提醒能力待后端建设</option>
                </select>
              </div>
            </div>
          </div>
        </div>
      </div>
      <div class="empty" v-else><b>未配置客服机器人</b><i>请通过 POST /v1/desk/bots 创建</i></div>
    </div>
  </div>
</template>
