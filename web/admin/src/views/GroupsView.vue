<!--
  群组管理页：群列表 / 群详情（成员·公告·消息）/ 创建群 / 解散 / 入群申请（占位）。
  1:1 还原设计稿 groups.js；数据源 /v1/admin/groups*。
  说明：冻结、全员禁言、入群申请审批暂无后端能力，对应控件静态占位。
-->
<script setup lang="ts">
import { onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { iconSVG } from "@/icons";
import { avatarHTML, badge, descGrid, emptyHTML } from "@/ui/dom";
import { openDrawer } from "@/ui/drawer";
import { confirmModal, openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtDate, fmtTime, timeAgo } from "@/utils/format";
import {
  createGroup,
  dismissGroup,
  getGroup,
  listGroupMembers,
  listGroupMessages,
  listGroups,
  muteGroupMember,
  mutateGroupMembers,
  setGroupRole,
  transferGroup,
  type GroupItem,
  type GroupMember,
} from "@/api/admin";

const route = useRoute();
const router = useRouter();

const state = reactive({ tab: "list" as "list" | "req", q: "", status: "all" });
const rows = ref<GroupItem[]>([]);
const loading = ref(false);
const page = ref(1);
const cursors = ref<string[]>([""]);
const hasMore = ref(false);

async function loadPage(p: number) {
  loading.value = true;
  try {
    const res = await listGroups(state.q, state.status, cursors.value[p - 1] || "", 8);
    if (res.code !== 0) {
      toast(res.msg || "加载群组失败", "error");
      return;
    }
    rows.value = res.data?.groups || [];
    hasMore.value = !!res.data?.has_more;
    page.value = p;
  } catch (e) {
    toast("加载群组失败：" + (e instanceof Error ? e.message : String(e)), "error");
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
  cursors.value[page.value] = rows.value[rows.value.length - 1].group_id;
  loadPage(page.value + 1);
}

function prevPage() {
  if (page.value > 1) loadPage(page.value - 1);
}

/** groupTypeName 群类型中文名。 */
function groupTypeName(t?: string): string {
  switch (t) {
    case "Work":
      return "Work 群";
    case "Public":
      return "公开群";
    case "Meeting":
      return "会议群";
    case "AVChatRoom":
      return "直播群";
    default:
      return t || "Work 群";
  }
}

function groupStatusBadge(g: GroupItem): string {
  return g.status === "dismissed" ? badge("neutral", "已解散") : badge("success", "正常");
}

/* ---------------- 解散 ---------------- */

function onDismiss(g: GroupItem) {
  confirmModal({
    title: "解散群组",
    icon: "trash",
    desc: `将解散群 <b>${esc(g.name || g.group_id)}（${esc(g.group_id)}）</b>，${g.member_count || 0} 名成员将被移出，群消息保留 30 天后清除。此操作不可恢复。`,
    okText: "确认解散",
    async onOk() {
      const res = await dismissGroup(g.group_id);
      if (res.code === 0) {
        toast(`群「${g.name || g.group_id}」已解散`, "warn");
        reload();
      } else {
        toast(res.msg || "解散失败", "error");
      }
    },
  });
}

/* ---------------- 群详情抽屉 ---------------- */

async function openDetail(gid: string) {
  const res = await getGroup(gid).catch(() => undefined);
  if (!res || res.code !== 0 || !res.data) {
    toast(res?.msg || "群不存在或已解散", "error");
    return;
  }
  const g = res.data as GroupItem & { max_member?: number; apply_mode?: string; invite_mode?: string };
  let members: GroupMember[] = [];
  let tab = "members";

  const membersRes = await listGroupMembers(gid, 200).catch(() => undefined);
  if (membersRes?.code === 0) members = membersRes.data?.members || [];

  function roleBadge(r: string): string {
    const lower = (r || "").toLowerCase();
    if (lower === "owner") return badge("brand", "群主", true);
    if (lower === "admin") return badge("cyan", "管理员", true);
    return badge("neutral", "成员", true);
  }

  function isMuted(m: GroupMember): boolean {
    return !!m.mute_until && m.mute_until * 1000 > Date.now();
  }

  function tabBody(): string {
    if (tab === "members") {
      return (
        `<div class="sec-title">成员管理（显示 ${members.length} / ${g.member_count || members.length}）</div>` +
        '<div class="member-grid">' +
        members
          .map(
            (m) =>
              '<div class="member-card">' +
              avatarHTML(m.user_id, { seed: m.user_id }) +
              `<div style="flex:1;min-width:0"><div class="fw6 fs12 ellipsis">${esc(m.user_id)}` +
              (isMuted(m)
                ? ' <span class="badge badge-warning no-dot" style="margin-left:4px">禁言中</span>'
                : "") +
              `</div><div class="fs11 text3">${esc(m.user_id)}</div></div>` +
              `<span class="mc-role">${roleBadge(m.role)}</span>` +
              ((m.role || "").toLowerCase() !== "owner"
                ? `<button class="link-btn" data-m-act="mute" data-uid="${esc(m.user_id)}">${isMuted(m) ? "解禁" : "禁言"}</button>` +
                  `<button class="link-btn danger" data-m-act="kick" data-uid="${esc(m.user_id)}">移出</button>`
                : "") +
              "</div>",
          )
          .join("") +
        "</div>" +
        '<div class="sec-title">管理操作</div>' +
        '<div class="flex gap10" style="flex-wrap:wrap">' +
        `<button class="btn btn-ghost btn-sm" id="gd-invite">${iconSVG("userPlus", 13)}邀请成员</button>` +
        `<button class="btn btn-ghost btn-sm" id="gd-role">${iconSVG("star", 13)}设置管理员</button>` +
        `<button class="btn btn-ghost btn-sm" id="gd-transfer">${iconSVG("swap", 13)}转让群主</button>` +
        "</div>"
      );
    }
    if (tab === "notice") {
      return (
        '<div class="sec-title">群公告</div>' +
        `<div class="mod-detail-content">${esc(g.notification || "暂无公告")}</div>` +
        '<div class="sec-title">群信息</div>' +
        descGrid([
          ["群 ID", esc(g.group_id)],
          ["群类型", esc(groupTypeName(g.type))],
          ["群主", esc(g.owner_id)],
          ["成员数", String(g.member_count ?? members.length) + (g.max_member ? " / " + g.max_member : "")],
          ["入群审批", esc(g.apply_mode || "-")],
          ["邀请模式", esc(g.invite_mode || "-")],
          ["创建时间", fmtTime(g.created_at)],
        ])
      );
    }
    /* msgs */
    return '<div id="gd-msgs"><div class="text3 fs12">加载中…</div></div>';
  }

  async function paintMsgs(wrap: HTMLElement) {
    const box = wrap.querySelector("#gd-msgs");
    if (!box) return;
    const startSeq = Math.max(0, (g as { msg_seq?: number }).msg_seq ? ((g as { msg_seq?: number }).msg_seq || 0) - 8 : 0);
    const res = await listGroupMessages(gid, startSeq, 8).catch(() => undefined);
    const msgs = (res?.code === 0 ? res.data?.messages || [] : []) as {
      msg_id: string;
      from_id: string;
      content?: Record<string, unknown>;
      status?: string;
      created_at?: string;
    }[];
    box.outerHTML =
      `<div id="gd-msgs"><div class="sec-title">近期群消息（${msgs.length}）</div>` +
      (msgs.length
        ? msgs
            .map((m) => {
              const text = typeof m.content?.text === "string" ? m.content.text : "[非文本消息]";
              return (
                '<div class="member-card" style="margin-bottom:8px;align-items:flex-start">' +
                avatarHTML(m.from_id, { seed: m.from_id }) +
                `<div style="flex:1;min-width:0"><div class="flex between"><b class="fs12">${esc(m.from_id)}</b><span class="fs11 text3 num">${timeAgo(m.created_at)}</span></div>` +
                `<div class="fs12 text2" style="margin-top:3px">${esc(text)}</div></div>` +
                (m.status === "revoked" ? badge("neutral", "已撤回") : "") +
                "</div>"
              );
            })
            .join("")
        : '<div class="text3 fs12">该群暂无消息记录</div>') +
      "</div>";
  }

  async function reloadMembers(wrap: HTMLElement) {
    const r = await listGroupMembers(gid, 200).catch(() => undefined);
    if (r?.code === 0) members = r.data?.members || [];
    const body = wrap.querySelector("#gd-body");
    if (body) body.innerHTML = tabBody();
    bindBody();
  }

  let bindBody: () => void;

  openDrawer({
    title: "群详情",
    sub: esc(g.group_id) + " · GET /v1/admin/groups/{group_id}",
    wide: true,
    body:
      '<div class="drawer-hero">' +
      avatarHTML(g.name || g.group_id, { seed: g.group_id, size: "xl" }) +
      `<div style="flex:1;min-width:0"><div class="dh-name">${esc(g.name || g.group_id)} ${groupStatusBadge(g)}</div>` +
      `<div class="dh-id">${esc(g.group_id)} · 群主 ${esc(g.owner_id)}</div>` +
      `<div class="dh-tags"><span class="tag">${g.member_count ?? members.length} 名成员</span><span class="tag">${esc(groupTypeName(g.type))}</span></div></div>` +
      // TODO(S17): 全员禁言无后端字段，开关仅作展示
      `<div style="text-align:right"><div class="fs11 text3" style="margin-bottom:6px">全员禁言</div><span class="switch" id="gd-muteall"></span></div>` +
      "</div>" +
      '<div class="tabs" style="margin:16px -20px 0;padding:0 20px" id="gd-tabs">' +
      [
        ["members", "成员"],
        ["notice", "公告与信息"],
        ["msgs", "消息记录"],
      ]
        .map(([k, label]) => `<button class="tab${k === tab ? " active" : ""}" data-tab="${k}">${label}</button>`)
        .join("") +
      "</div>" +
      '<div id="gd-body" style="margin-top:16px"></div>',
    foot:
      `<button class="btn btn-ghost" id="gd-history">${iconSVG("history", 15)}拉取群历史</button>` +
      (g.status !== "dismissed"
        ? `<button class="btn btn-danger" id="gd-dismiss">${iconSVG("trash", 15)}解散群</button>`
        : ""),
    onMount(wrap, close) {
      function paint() {
        const body = wrap.querySelector("#gd-body");
        if (body) body.innerHTML = tabBody();
        bindBody();
        if (tab === "msgs") paintMsgs(wrap);
      }
      bindBody = function () {
        wrap.querySelectorAll("#gd-tabs .tab").forEach((t) => {
          (t as HTMLButtonElement).onclick = () => {
            tab = t.getAttribute("data-tab") || "members";
            wrap.querySelectorAll("#gd-tabs .tab").forEach((x) => x.classList.toggle("active", x === t));
            paint();
          };
        });
        wrap.querySelectorAll("[data-m-act]").forEach((b) => {
          (b as HTMLButtonElement).onclick = () => {
            const uid = b.getAttribute("data-uid") || "";
            const m = members.find((x) => x.user_id === uid);
            if (!m) return;
            if (b.getAttribute("data-m-act") === "mute") {
              const unmute = isMuted(m);
              muteGroupMember(gid, uid, unmute ? 0 : 86400).then(async (r) => {
                if (r.code === 0) {
                  toast(unmute ? `已解除 ${uid} 的禁言` : `已禁言 ${uid}（24h）`, unmute ? "success" : "warn");
                  await reloadMembers(wrap);
                } else {
                  toast(r.msg || "操作失败", "error");
                }
              });
            } else {
              confirmModal({
                title: "移出成员",
                icon: "ban",
                desc: `确认将 <b>${esc(uid)}</b> 移出群「${esc(g.name || g.group_id)}」？`,
                okText: "确认移出",
                async onOk() {
                  const r = await mutateGroupMembers(gid, "remove", [uid]);
                  if (r.code === 0) {
                    toast(`已将 ${uid} 移出群组`);
                    await reloadMembers(wrap);
                    reload();
                  } else {
                    toast(r.msg || "操作失败", "error");
                  }
                },
              });
            }
          };
        });
        const invite = wrap.querySelector("#gd-invite") as HTMLButtonElement | null;
        if (invite)
          invite.onclick = () => {
            openModal({
              title: "邀请成员",
              icon: "userPlus",
              iconType: "brand",
              body:
                '<div class="field"><label>用户 ID<span class="req">*</span><span class="hint" style="font-weight:400">（多个用英文逗号分隔）</span></label>' +
                '<input class="input" id="iv-ids" placeholder="u_10001,u_10002"></div>',
              actions: [
                { text: "取消", onClick: (c) => c() },
                {
                  text: "邀请入群",
                  type: "btn-primary",
                  icon: "check",
                  onClick: async (c) => {
                    const ids = ((document.getElementById("iv-ids") as HTMLInputElement)?.value || "")
                      .split(",")
                      .map((s) => s.trim())
                      .filter(Boolean);
                    if (!ids.length) {
                      toast("请填写用户 ID", "error");
                      return;
                    }
                    const r = await mutateGroupMembers(gid, "add", ids);
                    if (r.code === 0) {
                      c();
                      toast(`已邀请 ${ids.length} 名成员入群`);
                      await reloadMembers(wrap);
                      reload();
                    } else {
                      toast(r.msg || "邀请失败", "error");
                    }
                  },
                },
              ],
            });
          };
        const roleBtn = wrap.querySelector("#gd-role") as HTMLButtonElement | null;
        if (roleBtn)
          roleBtn.onclick = () => {
            const candidates = members.filter((m) => (m.role || "").toLowerCase() !== "owner");
            if (!candidates.length) {
              toast("暂无可设置的成员", "warn");
              return;
            }
            openModal({
              title: "设置管理员",
              icon: "star",
              iconType: "brand",
              body:
                '<div class="field"><label>成员</label><select class="select" id="rl-uid">' +
                candidates
                  .map((m) => `<option value="${esc(m.user_id)}">${esc(m.user_id)}（${m.role}）</option>`)
                  .join("") +
                "</select></div>" +
                '<div class="field"><label>角色</label><select class="select" id="rl-role"><option value="Admin">管理员</option><option value="Member">普通成员</option></select></div>',
              actions: [
                { text: "取消", onClick: (c) => c() },
                {
                  text: "保存",
                  type: "btn-primary",
                  icon: "check",
                  onClick: async (c) => {
                    const uid = (document.getElementById("rl-uid") as HTMLSelectElement)?.value || "";
                    const role = (document.getElementById("rl-role") as HTMLSelectElement)?.value || "Admin";
                    const r = await setGroupRole(gid, uid, role);
                    if (r.code === 0) {
                      c();
                      toast(`已将 ${uid} 设为${role === "Admin" ? "管理员" : "普通成员"}`);
                      await reloadMembers(wrap);
                    } else {
                      toast(r.msg || "设置失败", "error");
                    }
                  },
                },
              ],
            });
          };
        const transfer = wrap.querySelector("#gd-transfer") as HTMLButtonElement | null;
        if (transfer)
          transfer.onclick = () => {
            const candidates = members.filter((m) => (m.role || "").toLowerCase() !== "owner");
            if (!candidates.length) {
              toast("群内暂无其他成员可受让", "warn");
              return;
            }
            openModal({
              title: "转让群主",
              icon: "swap",
              iconType: "brand",
              body:
                '<div class="field"><label>新群主</label><select class="select" id="tf-uid">' +
                candidates.map((m) => `<option value="${esc(m.user_id)}">${esc(m.user_id)}</option>`).join("") +
                "</select></div>" +
                '<p class="m-desc">原群主将变为普通成员。</p>',
              actions: [
                { text: "取消", onClick: (c) => c() },
                {
                  text: "确认转让",
                  type: "btn-primary",
                  icon: "swap",
                  onClick: async (c) => {
                    const uid = (document.getElementById("tf-uid") as HTMLSelectElement)?.value || "";
                    const r = await transferGroup(gid, uid);
                    if (r.code === 0) {
                      c();
                      toast(`群主已转让给 ${uid}`);
                      close();
                      openDetail(gid);
                      reload();
                    } else {
                      toast(r.msg || "转让失败", "error");
                    }
                  },
                },
              ],
            });
          };
      }
      paint();

      const muteSw = wrap.querySelector("#gd-muteall") as HTMLElement | null;
      if (muteSw)
        muteSw.onclick = () => {
          // TODO(S17): 全员禁言无后端字段，点击仅提示
          toast("全员禁言能力待后端建设", "info");
        };
      const historyBtn = wrap.querySelector("#gd-history") as HTMLButtonElement | null;
      if (historyBtn)
        historyBtn.onclick = () => {
          tab = "msgs";
          wrap.querySelectorAll("#gd-tabs .tab").forEach((x) =>
            x.classList.toggle("active", x.getAttribute("data-tab") === "msgs"),
          );
          paint();
        };
      const dismissBtn = wrap.querySelector("#gd-dismiss") as HTMLButtonElement | null;
      if (dismissBtn)
        dismissBtn.onclick = () => {
          close();
          onDismiss(g);
        };
    },
  });
}

/* ---------------- 创建群 ---------------- */

function openCreate() {
  openModal({
    title: "创建群组",
    icon: "chat",
    iconType: "brand",
    body:
      '<div class="field"><label>群名称<span class="req">*</span></label><input class="input" id="cg-name" placeholder="请输入群名称"></div>' +
      '<div class="form-row"><div class="field"><label>群类型</label><select class="select" id="cg-type"><option value="Work">Work 群（默认）</option><option value="Public">公开群</option><option value="Meeting">会议群</option><option value="AVChatRoom">直播群</option></select></div>' +
      '<div class="field"><label>群主用户 ID<span class="req">*</span></label><input class="input" id="cg-owner" placeholder="u_10001"></div></div>' +
      '<div class="field"><label>初始成员<span class="hint" style="font-weight:400">（多个用英文逗号分隔，可空）</span></label><input class="input" id="cg-members" placeholder="u_10002,u_10003"></div>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "创建群组",
        type: "btn-primary",
        icon: "plus",
        onClick: async (c) => {
          const name = (document.getElementById("cg-name") as HTMLInputElement)?.value.trim() || "";
          const type = (document.getElementById("cg-type") as HTMLSelectElement)?.value || "Work";
          const owner = (document.getElementById("cg-owner") as HTMLInputElement)?.value.trim() || "";
          const memberIDs = ((document.getElementById("cg-members") as HTMLInputElement)?.value || "")
            .split(",")
            .map((s) => s.trim())
            .filter(Boolean);
          if (!name || !owner) {
            toast("请填写群名称与群主 ID", "error");
            return;
          }
          const res = await createGroup(owner, name, type, memberIDs);
          if (res.code === 0) {
            c();
            toast(`群「${name}」创建成功`);
            state.tab = "list";
            reload();
          } else {
            toast(res.msg || "创建失败", "error");
          }
        },
      },
    ],
  });
}

/* ---------------- 生命周期 ---------------- */

let qTimer: ReturnType<typeof setTimeout> | undefined;
function onQInput(v: string) {
  if (qTimer) clearTimeout(qTimer);
  qTimer = setTimeout(() => {
    state.q = v.trim();
    reload();
  }, 220);
}

watch(
  () => route.query.focus,
  (focus) => {
    if (typeof focus === "string" && focus) {
      state.tab = "list";
      openDetail(focus);
      router.replace({ query: {} });
    }
  },
);

onMounted(() => {
  loadPage(1);
  const focus = route.query.focus;
  if (typeof focus === "string" && focus) {
    openDetail(focus);
    router.replace({ query: {} });
  }
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>群组管理</h1>
        <p>群生命周期管理、成员与角色维护、入群申请审批</p>
      </div>
      <div class="page-actions">
        <button class="btn btn-primary" id="g-create" @click="openCreate">
          <span v-html="iconSVG('plus', 15)"></span>创建群组
        </button>
      </div>
    </div>
    <div class="table-card">
      <div class="tabs">
        <button class="tab" :class="{ active: state.tab === 'list' }" @click="state.tab = 'list'">
          群列表
        </button>
        <button class="tab" :class="{ active: state.tab === 'req' }" @click="state.tab = 'req'">
          入群申请
        </button>
      </div>

      <template v-if="state.tab === 'list'">
        <div class="filter-bar">
          <span class="fb-search">
            <span v-html="iconSVG('search', 14)"></span>
            <input id="g-q" placeholder="搜索群 ID / 群名" :value="state.q" @input="onQInput(($event.target as HTMLInputElement).value)" />
          </span>
          <select class="fb-select" id="g-status" v-model="state.status" @change="reload">
            <option value="all">全部状态</option>
            <option value="normal">正常</option>
            <option value="dismissed">已解散</option>
          </select>
          <span class="fb-right text3 fs12">Work 群写扩散 · 小群模式</span>
        </div>
        <div id="group-table-box">
          <div class="empty" v-if="loading"><b>加载中…</b></div>
          <template v-else-if="rows.length">
            <div class="table-scroll">
              <table class="tbl">
                <thead>
                  <tr>
                    <th>群组</th>
                    <th>群主</th>
                    <th>成员</th>
                    <th class="num">消息 Seq</th>
                    <th>状态</th>
                    <th>创建时间</th>
                    <th style="text-align: right">操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr class="clickable" v-for="g in rows" :key="g.group_id" @click="openDetail(g.group_id)">
                    <td>
                      <div class="user-cell">
                        <span v-html="avatarHTML(g.name || g.group_id, { seed: g.group_id })"></span>
                        <div class="uc-meta">
                          <div class="uc-name">{{ g.name || g.group_id }}</div>
                          <div class="uc-id">{{ g.group_id }} · {{ groupTypeName(g.type) }}</div>
                        </div>
                      </div>
                    </td>
                    <td class="text2 fs12">{{ g.owner_id }}</td>
                    <td>
                      <div class="fs12 num fw6">{{ g.member_count ?? 0 }}</div>
                    </td>
                    <td class="num fw6">{{ g.msg_seq ?? 0 }}</td>
                    <td v-html="groupStatusBadge(g)"></td>
                    <td class="text2 fs12 num">{{ fmtDate(g.created_at) }}</td>
                    <td>
                      <div class="td-actions">
                        <button class="link-btn" @click.stop="openDetail(g.group_id)">
                          <span v-html="iconSVG('eye', 13)"></span>详情
                        </button>
                        <button class="link-btn danger" v-if="g.status !== 'dismissed'" @click.stop="onDismiss(g)">
                          <span v-html="iconSVG('trash', 13)"></span>解散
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
          <div class="empty" v-else v-html="emptyHTML('未找到群组', '尝试调整搜索或筛选条件')"></div>
        </div>
      </template>

      <!-- TODO(S17): 入群申请审批无后端管理接口，静态占位 -->
      <div id="group-table-box" v-else>
        <div class="empty" v-html="emptyHTML('暂无待审批的入群申请', '入群申请审批能力待后端建设')"></div>
      </div>
    </div>
  </div>
</template>
