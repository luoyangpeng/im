<!--
  消息管理页：单聊 / 群聊消息查询（seq 游标翻页）、上下文抽屉、代发与批量发送、强制撤回。
  1:1 还原设计稿 messages.js；数据源 /v1/admin/messages/*。
-->
<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { iconSVG } from "@/icons";
import { avatarHTML, badge, emptyHTML } from "@/ui/dom";
import { openDrawer } from "@/ui/drawer";
import { confirmModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtTime } from "@/utils/format";
import {
  listC2CMessages,
  listGroupMessages,
  revokeMessage,
  sendBatchMessage,
  sendC2CMessage,
  sendGroupMessage,
} from "@/api/admin";
import { useSessionStore } from "@/stores/session";

const route = useRoute();
const router = useRouter();
const store = useSessionStore();

/** TYPE_MAP 消息类型枚举 → [名称, 图标]（对齐协议 MSG_* = 1~6）。 */
const TYPE_MAP: Record<number, [string, string]> = {
  1: ["文本", "message"],
  2: ["图片", "image"],
  3: ["语音", "mic"],
  4: ["视频", "video"],
  5: ["文件", "file"],
  6: ["位置", "location"],
  7: ["自定义", "zap"],
};

function typeChip(t: number | undefined): string {
  const m = TYPE_MAP[t || 1] || TYPE_MAP[1];
  return `<span class="msg-type">${iconSVG(m[1], 13)}${m[0]}</span>`;
}

interface MsgRow {
  msg_id: string;
  from_id: string;
  to_id?: string;
  group_id?: string;
  msg_seq: number;
  msg_type: number;
  content?: Record<string, unknown>;
  status: string;
  created_at?: string;
}

const state = reactive({ tab: "c2c" as "c2c" | "group" | "send" });
const fromID = ref("");
const toID = ref("");
const groupID = ref("");
const rows = ref<MsgRow[]>([]);
const loading = ref(false);
const queried = ref(false);
const page = ref(1);
const seqStack = ref<number[]>([0]); // seqStack[i] 为第 i+1 页的 start_seq
const hasMore = ref(false);

/** preview 生成内容预览文本。 */
function preview(m: MsgRow): string {
  const c = m.content || {};
  if (typeof c.text === "string" && c.text) return c.text;
  const name = (TYPE_MAP[m.msg_type] || TYPE_MAP[1])[0];
  return `[${name}消息]`;
}

async function query(p: number) {
  if (state.tab === "c2c") {
    if (!fromID.value.trim() || !toID.value.trim()) {
      toast("请填写发送者与接收者 ID", "error");
      return;
    }
  } else if (!groupID.value.trim()) {
    toast("请填写群 ID", "error");
    return;
  }
  loading.value = true;
  try {
    const startSeq = seqStack.value[p - 1] ?? 0;
    if (state.tab === "c2c") {
      const res = await listC2CMessages(fromID.value.trim(), toID.value.trim(), startSeq, 9);
      if (res.code !== 0) {
        toast(res.msg || "查询失败", "error");
        return;
      }
      rows.value = (res.data?.messages || []) as MsgRow[];
      hasMore.value = !!(res.data as { has_more?: boolean } | undefined)?.has_more;
    } else {
      const res = await listGroupMessages(groupID.value.trim(), startSeq, 9);
      if (res.code !== 0) {
        toast(res.msg || "查询失败", "error");
        return;
      }
      rows.value = ((res.data?.messages || []) as MsgRow[]).map((m) => ({
        ...m,
        group_id: groupID.value.trim(),
      }));
      hasMore.value = !!(res.data as { has_more?: boolean } | undefined)?.has_more;
    }
    page.value = p;
    queried.value = true;
  } catch (e) {
    toast("查询失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    loading.value = false;
  }
}

function newQuery() {
  seqStack.value = [0];
  query(1);
}

function nextPage() {
  if (!hasMore.value || !rows.value.length) return;
  seqStack.value[page.value] = rows.value[rows.value.length - 1].msg_seq;
  query(page.value + 1);
}

function prevPage() {
  if (page.value > 1) query(page.value - 1);
}

function switchTab(tab: "c2c" | "group" | "send") {
  state.tab = tab;
  rows.value = [];
  queried.value = false;
  page.value = 1;
  seqStack.value = [0];
}

/* ---------------- 强制撤回 ---------------- */

function forceRevoke(m: MsgRow) {
  confirmModal({
    title: "强制撤回消息",
    icon: "revoke",
    desc: `将撤回消息 <b class="mono">${esc(m.msg_id)}</b>（不受 2 分钟时限约束），全端漫游同步删除，且无法恢复。`,
    okText: "确认强撤",
    async onOk() {
      const res = await revokeMessage(m.msg_id, state.tab === "group" ? "group" : "c2c");
      if (res.code === 0) {
        m.status = "revoked";
        toast("消息已强制撤回并同步全端");
      } else {
        toast(res.msg || "撤回失败", "error");
      }
    },
  });
}

/* ---------------- 上下文抽屉（真实漫游数据） ---------------- */

async function openContext(m: MsgRow) {
  // 以目标消息为锚点向前取 3 条、向后取 3 条，还原会话流
  const anchor = Math.max(0, m.msg_seq - 4);
  let flow: MsgRow[] = [m];
  if (state.tab === "c2c") {
    const res = await listC2CMessages(fromID.value.trim(), toID.value.trim(), anchor, 7).catch(
      () => undefined,
    );
    if (res?.code === 0 && res.data?.messages?.length) flow = res.data.messages as MsgRow[];
  } else {
    const res = await listGroupMessages(groupID.value.trim(), anchor, 7).catch(() => undefined);
    if (res?.code === 0 && res.data?.messages?.length) flow = res.data.messages as MsgRow[];
  }
  const body =
    '<div class="chat-flow">' +
    flow
      .map((f) => {
        const mine = state.tab === "c2c" ? f.from_id === fromID.value.trim() : false;
        const revoked = f.status === "revoked";
        const isTarget = f.msg_id === m.msg_id;
        const content = revoked
          ? "消息已被撤回"
          : f.msg_type === 1
            ? esc(preview(f))
            : `[${(TYPE_MAP[f.msg_type] || TYPE_MAP[1])[0]}消息] ${esc(preview(f))}`;
        return (
          `<div class="chat-row ${mine ? "mine" : ""}${revoked ? " revoked" : ""}">` +
          avatarHTML(f.from_id, { seed: f.from_id }) +
          `<div><div class="chat-bubble"${isTarget ? ' style="outline:1px solid var(--brand)"' : ""}>${content}</div>` +
          `<div class="chat-meta" style="${mine ? "justify-content:flex-end" : ""}"><span>${esc(f.from_id)}</span><span>${fmtTime(f.created_at)}</span></div></div></div>`
        );
      })
      .join("") +
    "</div>";
  openDrawer({
    title: "消息上下文",
    sub:
      esc(m.msg_id) +
      (state.tab === "c2c"
        ? ` · c2c:${esc(fromID.value.trim())}|${esc(toID.value.trim())}`
        : ` · ${esc(groupID.value.trim())}`),
    body,
    foot: `<button class="btn btn-ghost" id="ctx-roam">${iconSVG("history", 15)}拉取完整漫游</button>`,
    onMount(wrap) {
      const btn = wrap.querySelector("#ctx-roam") as HTMLButtonElement | null;
      if (btn)
        btn.onclick = () => {
          toast("漫游数据已通过 seq 游标分页拉取（GET /v1/admin/messages/*）", "info");
        };
    },
  });
}

/* ---------------- 代发消息 ---------------- */

const send = reactive({ from: "system", customFrom: "", to: "", content: "" });

async function doSend() {
  const targets = send.to
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  if (!targets.length) {
    toast("请填写接收用户 ID", "error");
    return;
  }
  if (targets.length > 500) {
    toast("批量发送单次最多 500 个接收者", "error");
    return;
  }
  if (!send.content.trim()) {
    toast("请输入消息内容", "error");
    return;
  }
  let from = "official";
  if (send.from === "admin") from = store.session.adminUser || "administrator";
  if (send.from === "custom") {
    from = send.customFrom.trim();
    if (!from) {
      toast("请填写指定发送用户 ID", "error");
      return;
    }
  }
  const res =
    targets.length > 1
      ? await sendBatchMessage(from, targets, send.content.trim())
      : await sendC2CMessage(from, targets[0], send.content.trim());
  if (res.code === 0) {
    toast(targets.length > 1 ? `批量发送完成：${targets.length} 条已入投递队列` : "消息已发送并实时投递");
    send.content = "";
    // 若当前正查询该会话，刷新列表
    if (
      state.tab === "c2c" &&
      queried.value &&
      (fromID.value.trim() === from || toID.value.trim() === from)
    ) {
      newQuery();
    }
  } else {
    toast(res.msg || "发送失败", "error");
  }
}

/* ---------------- 群聊代发 ---------------- */

const gsend = reactive({ from: "", group_id: "", content: "" });

async function doGroupSend() {
  if (!gsend.group_id.trim()) {
    toast("请填写群 ID", "error");
    return;
  }
  if (!gsend.content.trim()) {
    toast("请输入消息内容", "error");
    return;
  }
  const from = gsend.from.trim() || store.session.adminUser || "administrator";
  const res = await sendGroupMessage(from, gsend.group_id.trim(), gsend.content.trim());
  if (res.code === 0) {
    toast("群消息已发送");
    gsend.content = "";
    if (state.tab === "group" && queried.value && groupID.value.trim() === gsend.group_id.trim()) {
      newQuery();
    }
  } else {
    toast(res.msg || "发送失败", "error");
  }
}

onMounted(() => {
  // 用户详情「代发消息」跳转：?tab=send&to=<uid>
  if (route.query.tab === "send") {
    state.tab = "send";
    if (typeof route.query.to === "string") send.to = route.query.to;
    router.replace({ query: {} });
  }
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>消息管理</h1>
        <p>历史消息查询、上下文审查、管理员代发与强制撤回</p>
      </div>
      <div class="page-actions">
        <button class="btn btn-ghost" id="m-export" @click="toast('消息导出能力待建设', 'info')">
          <span v-html="iconSVG('download', 15)"></span>导出查询结果
        </button>
      </div>
    </div>
    <div class="table-card">
      <div class="tabs">
        <button class="tab" :class="{ active: state.tab === 'c2c' }" @click="switchTab('c2c')">
          单聊消息
        </button>
        <button class="tab" :class="{ active: state.tab === 'group' }" @click="switchTab('group')">
          群聊消息
        </button>
        <button class="tab" :class="{ active: state.tab === 'send' }" @click="switchTab('send')">
          <span v-html="iconSVG('send', 13)"></span>代发消息
        </button>
      </div>

      <template v-if="state.tab !== 'send'">
        <div class="filter-bar">
          <template v-if="state.tab === 'c2c'">
            <span class="fb-search">
              <span v-html="iconSVG('search', 14)"></span>
              <input v-model="fromID" placeholder="发送者 ID" @keyup.enter="newQuery" />
            </span>
            <span class="fb-search">
              <span v-html="iconSVG('search', 14)"></span>
              <input v-model="toID" placeholder="接收者 ID" @keyup.enter="newQuery" />
            </span>
          </template>
          <span class="fb-search" v-else>
            <span v-html="iconSVG('search', 14)"></span>
            <input v-model="groupID" placeholder="群 ID" @keyup.enter="newQuery" />
          </span>
          <button class="btn btn-primary btn-sm" @click="newQuery">
            <span v-html="iconSVG('search', 13)"></span>查询
          </button>
          <span class="fb-right text3 fs12">漫游按 msg_seq 游标翻页</span>
        </div>

        <div id="msg-table-box">
          <div class="empty" v-if="loading"><b>查询中…</b></div>
          <div class="empty" v-else-if="!queried" v-html="emptyHTML('输入条件开始查询', state.tab === 'c2c' ? '单聊需同时填写发送者与接收者 ID' : '填写群 ID 拉取群漫游消息')"></div>
          <template v-else-if="rows.length">
            <div class="table-scroll">
              <table class="tbl">
                <thead>
                  <tr>
                    <th>消息 ID</th>
                    <th>类型</th>
                    <th>{{ state.tab === "c2c" ? "发送者 → 接收者" : "发送者 / 所在群" }}</th>
                    <th>内容预览</th>
                    <th>发送时间</th>
                    <th>状态</th>
                    <th style="text-align: right">操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="m in rows" :key="m.msg_id">
                    <td class="mono">{{ m.msg_id }}</td>
                    <td v-html="typeChip(m.msg_type)"></td>
                    <td>
                      <div class="fs12" v-if="state.tab === 'c2c'">
                        <b>{{ m.from_id }}</b> <span class="text3">→</span> <b>{{ m.to_id }}</b>
                      </div>
                      <div class="td-sub mono" v-if="state.tab === 'c2c'">seq {{ m.msg_seq }}</div>
                      <template v-else>
                        <div class="fs12"><b>{{ m.from_id }}</b></div>
                        <div class="td-sub">{{ m.group_id }}</div>
                      </template>
                    </td>
                    <td class="msg-preview ellipsis text2" :title="preview(m)">{{ preview(m) }}</td>
                    <td class="text2 fs12 num">{{ fmtTime(m.created_at) }}</td>
                    <td v-html="m.status === 'revoked' ? badge('neutral', '已撤回') : badge('success', '正常')"></td>
                    <td>
                      <div class="td-actions">
                        <button class="link-btn" @click="openContext(m)">
                          <span v-html="iconSVG('eye', 13)"></span>上下文
                        </button>
                        <button class="link-btn danger" v-if="m.status !== 'revoked'" @click="forceRevoke(m)">
                          <span v-html="iconSVG('revoke', 13)"></span>强撤
                        </button>
                      </div>
                    </td>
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
          <div class="empty" v-else v-html="emptyHTML('未查询到消息', '可调整查询条件后重试')"></div>
        </div>
      </template>

      <div style="padding: 14px" v-else>
        <div class="card">
          <div class="card-head">
            <span class="card-title">
              <span v-html="iconSVG('send', 16)"></span>代发消息<span class="sub">POST /v1/admin/messages/c2c · /batch · /group</span>
            </span>
          </div>
          <div class="card-body">
            <div class="form-row">
              <div class="field">
                <label>发送身份</label>
                <select class="select" id="sd-from" v-model="send.from">
                  <option value="system">系统通知号（official）</option>
                  <option value="admin">管理员身份</option>
                  <option value="custom">指定用户代发</option>
                </select>
              </div>
              <div class="field" v-if="send.from === 'custom'">
                <label>发送用户 ID<span class="req">*</span></label>
                <input class="input" v-model="send.customFrom" placeholder="u_10001" />
              </div>
              <div class="field">
                <label>
                  接收用户 ID<span class="req">*</span
                  ><span class="hint" style="font-weight: 400">（批量用英文逗号分隔，≤500）</span>
                </label>
                <input class="input" id="sd-to" v-model="send.to" placeholder="u_10001 或 u_10001,u_10002,…" />
              </div>
            </div>
            <div class="field">
              <label>消息内容（文本）<span class="req">*</span></label>
              <textarea class="textarea" id="sd-content" v-model="send.content" placeholder="输入要发送的内容…"></textarea>
            </div>
            <div class="flex gap10">
              <button class="btn btn-primary" id="sd-send" @click="doSend">
                <span v-html="iconSVG('send', 15)"></span>发送消息
              </button>
              <span class="hint fs11 text3" style="align-self: center">发送方多端回显，接收方实时 + 漫游可达</span>
            </div>
          </div>
        </div>

        <div class="card" style="margin-top: 14px">
          <div class="card-head">
            <span class="card-title">
              <span v-html="iconSVG('chat', 16)"></span>代发群消息<span class="sub">POST /v1/admin/messages/group</span>
            </span>
          </div>
          <div class="card-body">
            <div class="form-row">
              <div class="field">
                <label>发送用户 ID<span class="hint" style="font-weight: 400">（留空使用管理员身份，须为群成员）</span></label>
                <input class="input" v-model="gsend.from" placeholder="u_10001" />
              </div>
              <div class="field">
                <label>群 ID<span class="req">*</span></label>
                <input class="input" v-model="gsend.group_id" placeholder="g_10001" />
              </div>
            </div>
            <div class="field">
              <label>消息内容（文本）<span class="req">*</span></label>
              <textarea class="textarea" v-model="gsend.content" placeholder="输入要发送的群消息…"></textarea>
            </div>
            <div class="flex gap10">
              <button class="btn btn-primary" @click="doGroupSend">
                <span v-html="iconSVG('send', 15)"></span>发送群消息
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
