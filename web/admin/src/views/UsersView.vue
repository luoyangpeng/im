<!--
  用户管理页：账号列表 / 详情抽屉（资料·设备·标签·关系链·统计）/ 批量导入。
  1:1 还原设计稿 users.js；数据源 /v1/admin/accounts + presence + tags + push/devices。
  说明：地区/性别/签名/好友/黑名单/个人消息统计暂无后端读接口，对应区块静态占位。
-->
<script setup lang="ts">
import { onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { iconSVG } from "@/icons";
import { avatarHTML, badge, descGrid, emptyHTML, userCell } from "@/ui/dom";
import { openDrawer } from "@/ui/drawer";
import { confirmModal, openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtDate, fmtTime, timeAgo } from "@/utils/format";
import {
  getAccount,
  getPresence,
  getUserTags,
  importAccounts,
  invalidateAccount,
  listAccounts,
  listPushDevices,
  setUserTags,
  unbindPushDevice,
  updateProfile,
  type AccountItem,
  type PushDevice,
} from "@/api/admin";

const route = useRoute();
const router = useRouter();

const state = reactive({ q: "", status: "all", online: "all" });

interface UserRow extends AccountItem {
  online: boolean;
  tags: string[];
}

const rows = ref<UserRow[]>([]);
const loading = ref(false);
const page = ref(1);
const cursors = ref<string[]>([""]); // cursors[i] 为第 i+1 页使用的游标
const hasMore = ref(false);

/** filtered 客户端筛选当前页（后端列表接口仅支持 q+cursor）。 */
function filtered(): UserRow[] {
  return rows.value.filter((u) => {
    if (state.status !== "all") {
      const banned = u.status === "disabled";
      if (state.status === "banned" && !banned) return false;
      if (state.status === "normal" && banned) return false;
    }
    if (state.online === "online" && !u.online) return false;
    if (state.online === "offline" && u.online) return false;
    return true;
  });
}

async function loadPage(p: number) {
  loading.value = true;
  try {
    const cursor = cursors.value[p - 1] || "";
    const res = await listAccounts(state.q, cursor, 8);
    if (res.code !== 0) {
      toast(res.msg || "加载账号失败", "error");
      return;
    }
    const accounts = res.data?.accounts || [];
    hasMore.value = !!res.data?.has_more;
    page.value = p;
    const ids = accounts.map((a) => a.user_id);
    const [presence, tagList] = await Promise.all([
      getPresence(ids).catch(() => new Map<string, boolean>()),
      Promise.all(ids.map((id) => getUserTags(id).catch(() => undefined))),
    ]);
    rows.value = accounts.map((a, i) => ({
      ...a,
      online: presence.get(a.user_id) || false,
      tags: tagList[i]?.code === 0 ? tagList[i]?.data?.tags || [] : [],
    }));
  } catch (e) {
    toast("加载账号失败：" + (e instanceof Error ? e.message : String(e)), "error");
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
  cursors.value[page.value] = rows.value[rows.value.length - 1].user_id;
  loadPage(page.value + 1);
}

function prevPage() {
  if (page.value > 1) loadPage(page.value - 1);
}

function statusBadge(u: UserRow): string {
  if (u.status === "disabled") return badge("danger", "已封禁");
  return u.online ? badge("success", "在线") : badge("neutral", "离线");
}

/* ---------------- 行操作 ---------------- */

function kickUser(u: UserRow) {
  confirmModal({
    title: "踢用户下线",
    icon: "kick",
    desc: `将使用户 <b>${esc(u.user_id)}</b> 的全部在线连接立即断开，并使其登录态失效（invalidBefore 生效），需重新登录。`,
    okText: "确认踢下线",
    async onOk() {
      const res = await invalidateAccount(u.user_id, false);
      if (res.code === 0) {
        u.online = false;
        toast(`已将 ${u.user_id} 踢下线`);
      } else {
        toast(res.msg || "操作失败", "error");
      }
    },
  });
}

function banUser(u: UserRow) {
  confirmModal({
    title: "封禁账号",
    icon: "ban",
    desc: `封禁后 <b>${esc(u.user_id)}</b> 将无法登录、收发消息，历史消息保留。可在用户详情中随时解封。`,
    okText: "确认封禁",
    async onOk() {
      const res = await invalidateAccount(u.user_id, true);
      if (res.code === 0) {
        u.status = "disabled";
        u.online = false;
        toast(`${u.user_id} 已被封禁`, "warn");
      } else {
        toast(res.msg || "操作失败", "error");
      }
    },
  });
}

function unbanUser(u: UserRow) {
  // 后端无独立解封接口：accounts/import 为 upsert 语义，冲突时恢复 status=active
  importAccounts([u.user_id]).then((res) => {
    if (res.code === 0) {
      u.status = "active";
      toast(`${u.user_id} 已解除封禁`);
    } else {
      toast(res.msg || "操作失败", "error");
    }
  });
}

/* ---------------- 详情抽屉 ---------------- */

async function openDetail(uid: string) {
  const accRes = await getAccount(uid).catch(() => undefined);
  const acc: AccountItem =
    accRes?.code === 0 && accRes.data
      ? accRes.data
      : { sdk_app_id: "", user_id: uid, status: "active", created_at: "", updated_at: "" };
  const [presence, tagsRes, devRes] = await Promise.all([
    getPresence([uid]).catch(() => new Map<string, boolean>()),
    getUserTags(uid).catch(() => undefined),
    listPushDevices(uid).catch(() => undefined),
  ]);
  const u: UserRow = {
    ...acc,
    online: presence.get(uid) || false,
    tags: tagsRes?.code === 0 ? tagsRes.data?.tags || [] : [],
  };
  let devices: PushDevice[] = devRes?.code === 0 ? devRes.data?.devices || [] : [];
  let tab = "profile";

  function tabHTML(): string {
    if (tab === "profile") {
      return (
        '<div class="sec-title">基础资料</div>' +
        descGrid([
          ["用户 ID", esc(u.user_id)],
          // TODO(S17): 昵称/性别/地区/签名无资料读接口，仅能代改（PUT /profiles/{uid}）
          ["昵称", '<span class="text3">（无资料读接口）</span>'],
          ["注册时间", fmtTime(u.created_at) || "-"],
          ["最后更新", u.updated_at ? timeAgo(u.updated_at) : "-"],
          [
            "账号状态",
            u.status === "disabled"
              ? '<span class="c-danger">已封禁</span>'
              : '<span class="c-success">正常</span>',
          ],
        ]) +
        '<div class="sec-title">资料维护</div>' +
        '<div class="flex gap10"><button class="btn btn-ghost btn-sm" id="ud-edit-profile">' +
        iconSVG("edit", 13) +
        '管理员代改资料</button>' +
        '<button class="btn btn-ghost btn-sm" id="ud-copy">' +
        iconSVG("copy", 13) +
        "复制用户 ID</button></div>"
      );
    }
    if (tab === "devices") {
      return (
        `<div class="sec-title">登录设备（${devices.length} 台已绑定推送）</div>` +
        (devices.length
          ? devices
              .map((d) => {
                const platform = d.platform || "unknown";
                const devIcon = /web|windows|mac|pc/i.test(platform) ? "laptop" : "device";
                return (
                  '<div class="member-card" style="margin-bottom:9px">' +
                  `<span class="sc-icon" style="width:32px;height:32px;background:var(--bg-hover);color:var(--text-2)">${iconSVG(devIcon, 16)}</span>` +
                  `<div style="flex:1;min-width:0"><div class="fw6 fs12">${esc(platform)} · ${esc(d.vendor || "-")}</div>` +
                  `<div class="fs11 text3 num">${esc(d.device_id)}${d.updated_at ? " · 更新于 " + timeAgo(d.updated_at) : ""}</div></div>` +
                  badge("cyan", "推送通道", true) +
                  `<button class="link-btn danger" data-unbind="${esc(d.device_id)}">${iconSVG("trash", 13)}解绑</button>` +
                  "</div>"
                );
              })
              .join("")
          : '<div class="text3 fs12" style="padding:8px 2px">暂无绑定设备</div>') +
        '<div class="hint fs11 text3 mt8">解绑后该设备的推送 Token 立即失效（DELETE /v1/admin/push/devices/{device_id}）</div>'
      );
    }
    if (tab === "tags") {
      return (
        '<div class="sec-title">用户标签（用于精准推送圈选）</div>' +
        '<div class="flex gap6" style="flex-wrap:wrap" id="ud-tag-box">' +
        u.tags
          .map(
            (t) =>
              `<span class="tag">${esc(t)}<span class="tag-x" data-tag="${esc(t)}">${iconSVG("close", 10)}</span></span>`,
          )
          .join("") +
        `<span class="tag tag-add" id="ud-tag-add" style="cursor:pointer">${iconSVG("plus", 12)}添加标签</span>` +
        "</div>" +
        '<div class="sec-title">可选标签</div>' +
        '<div class="flex gap6" style="flex-wrap:wrap">' +
        ["VIP", "高活跃", "新注册", "付费用户", "内测", "直播主播", "沉默7日"]
          .filter((t) => u.tags.indexOf(t) < 0)
          .map((t) => `<span class="tag tag-add" data-add-tag="${t}" style="cursor:pointer">${esc(t)}</span>`)
          .join("") +
        "</div>"
      );
    }
    if (tab === "relation") {
      // TODO(S17): 好友/黑名单无后端领域，静态占位
      return (
        '<div class="sec-title">好友</div>' +
        emptyHTML("暂无关系链数据", "好友 / 黑名单能力待后端建设") +
        '<div class="sec-title">黑名单</div>' +
        '<div class="text3 fs12" style="padding:8px 2px">黑名单能力待后端建设</div>'
      );
    }
    /* stats */
    // TODO(S17): 个人维度消息统计无后端接口，静态占位
    return (
      '<div class="sec-title">今日表现</div>' +
      emptyHTML("暂无个人统计数据", "按用户聚合的消息/通话指标待后端建设")
    );
  }

  function bodyHTML(): string {
    const tagsHTML = u.tags.map((t) => `<span class="tag">${esc(t)}</span>`).join("");
    return (
      '<div class="drawer-hero">' +
      avatarHTML(u.user_id, { seed: u.user_id, size: "xl", online: u.online }) +
      `<div style="flex:1;min-width:0"><div class="dh-name">${esc(u.user_id)} ${statusBadge(u)}</div>` +
      `<div class="dh-id">${esc(u.user_id)} · 注册于 ${fmtDate(u.created_at)}</div>` +
      `<div class="dh-tags">${tagsHTML}</div></div>` +
      "</div>" +
      '<div class="tabs" style="margin:16px -20px 0;padding:0 20px" id="ud-tabs">' +
      [
        ["profile", "资料"],
        ["devices", `设备 (${devices.length})`],
        ["tags", "标签"],
        ["relation", "好友 / 黑名单"],
        ["stats", "消息统计"],
      ]
        .map(
          ([k, label]) =>
            `<button class="tab${k === tab ? " active" : ""}" data-tab="${k}">${label}</button>`,
        )
        .join("") +
      "</div>" +
      `<div id="ud-body" style="margin-top:16px">${tabHTML()}</div>`
    );
  }

  /** persistTags 将当前标签集合覆盖式写回后端。 */
  async function persistTags(): Promise<boolean> {
    const res = await setUserTags(u.user_id, u.tags);
    if (res.code !== 0) {
      toast(res.msg || "标签保存失败", "error");
      return false;
    }
    return true;
  }

  openDrawer({
    title: "用户详情",
    sub: "PUT /v1/admin/profiles/" + esc(u.user_id),
    wide: true,
    body: bodyHTML(),
    foot:
      (u.status === "disabled"
        ? `<button class="btn btn-success" id="ud-unban">${iconSVG("checkCircle", 15)}解除封禁</button>`
        : `<button class="btn btn-danger" id="ud-ban">${iconSVG("ban", 15)}封禁账号</button>`) +
      `<button class="btn btn-primary" id="ud-send">${iconSVG("send", 15)}代发消息</button>`,
    onMount(wrap, close) {
      function bindBody() {
        wrap.querySelectorAll("#ud-tabs .tab").forEach((t) => {
          (t as HTMLButtonElement).onclick = () => {
            tab = t.getAttribute("data-tab") || "profile";
            wrap.querySelectorAll("#ud-tabs .tab").forEach((x) => x.classList.toggle("active", x === t));
            const body = wrap.querySelector("#ud-body");
            if (body) body.innerHTML = tabHTML();
            bindBody();
          };
        });
        const ep = wrap.querySelector("#ud-edit-profile") as HTMLButtonElement | null;
        if (ep) ep.onclick = () => editProfile(u);
        const cp = wrap.querySelector("#ud-copy") as HTMLButtonElement | null;
        if (cp)
          cp.onclick = () => {
            navigator.clipboard?.writeText(u.user_id).catch(() => {});
            toast("用户 ID 已复制：" + u.user_id, "info");
          };
        wrap.querySelectorAll("[data-unbind]").forEach((b) => {
          (b as HTMLButtonElement).onclick = () => {
            const did = b.getAttribute("data-unbind") || "";
            confirmModal({
              title: "解绑设备",
              icon: "trash",
              desc: `确认解绑设备 <b>${esc(did)}</b>？解绑后该设备推送 Token 立即失效。`,
              okText: "确认解绑",
              async onOk() {
                const res = await unbindPushDevice(u.user_id, did);
                if (res.code === 0) {
                  devices = devices.filter((d) => d.device_id !== did);
                  toast("设备已解绑");
                  close();
                  openDetail(u.user_id);
                } else {
                  toast(res.msg || "解绑失败", "error");
                }
              },
            });
          };
        });
        wrap.querySelectorAll("[data-tag]").forEach((x) => {
          (x as HTMLElement).onclick = async () => {
            const tag = x.getAttribute("data-tag") || "";
            const next = u.tags.filter((t) => t !== tag);
            const prev = u.tags;
            u.tags = next;
            if (await persistTags()) {
              toast("标签已移除");
              close();
              openDetail(u.user_id);
            } else {
              u.tags = prev;
            }
          };
        });
        wrap.querySelectorAll("[data-add-tag]").forEach((x) => {
          (x as HTMLElement).onclick = async () => {
            const tag = x.getAttribute("data-add-tag") || "";
            if (!tag) return;
            const prev = u.tags;
            u.tags = [...u.tags, tag];
            if (await persistTags()) {
              toast("标签已添加");
              close();
              openDetail(u.user_id);
            } else {
              u.tags = prev;
            }
          };
        });
        const addBtn = wrap.querySelector("#ud-tag-add") as HTMLElement | null;
        if (addBtn)
          addBtn.onclick = () => {
            openModal({
              title: "添加标签",
              icon: "plus",
              iconType: "brand",
              body: '<div class="field"><label>标签名<span class="req">*</span></label><input class="input" id="tag-name" placeholder="请输入标签名"></div>',
              actions: [
                { text: "取消", onClick: (c) => c() },
                {
                  text: "添加",
                  type: "btn-primary",
                  icon: "check",
                  onClick: async (c) => {
                    const input = document.getElementById("tag-name") as HTMLInputElement | null;
                    const name = input?.value.trim();
                    if (!name) {
                      toast("请输入标签名", "error");
                      return;
                    }
                    if (u.tags.includes(name)) {
                      c();
                      return;
                    }
                    const prev = u.tags;
                    u.tags = [...u.tags, name];
                    if (await persistTags()) {
                      c();
                      toast("已添加标签");
                      close();
                      openDetail(u.user_id);
                    } else {
                      u.tags = prev;
                    }
                  },
                },
              ],
            });
          };
      }
      bindBody();

      const banBtn = wrap.querySelector("#ud-ban") as HTMLButtonElement | null;
      if (banBtn)
        banBtn.onclick = () => {
          close();
          banUser(u);
        };
      const unbanBtn = wrap.querySelector("#ud-unban") as HTMLButtonElement | null;
      if (unbanBtn)
        unbanBtn.onclick = () => {
          close();
          unbanUser(u);
        };
      const sendBtn = wrap.querySelector("#ud-send") as HTMLButtonElement | null;
      if (sendBtn)
        sendBtn.onclick = () => {
          close();
          router.push({ name: "messages", query: { tab: "send", to: u.user_id } });
        };
    },
  });
}

/** editProfile 管理员代改资料（后端仅支持昵称与头像 URL）。 */
function editProfile(u: UserRow) {
  openModal({
    title: "管理员代改资料",
    icon: "edit",
    iconType: "brand",
    body:
      '<div class="field"><label>昵称<span class="req">*</span></label><input class="input" id="ep-nick" placeholder="请输入新昵称"></div>' +
      '<div class="field"><label>头像 URL</label><input class="input" id="ep-face" placeholder="https://…"></div>' +
      '<div class="hint fs11 text3 mt8">保存后全端即时生效（PUT /v1/admin/profiles/{user_id}）。</div>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "保存修改",
        type: "btn-primary",
        icon: "check",
        onClick: async (c) => {
          const nick = (document.getElementById("ep-nick") as HTMLInputElement)?.value.trim() || "";
          const face = (document.getElementById("ep-face") as HTMLInputElement)?.value.trim() || "";
          if (!nick && !face) {
            toast("请至少填写一项", "error");
            return;
          }
          const res = await updateProfile(u.user_id, nick, face);
          if (res.code === 0) {
            c();
            toast("资料已更新并同步全端");
          } else {
            toast(res.msg || "保存失败", "error");
          }
        },
      },
    ],
  });
}

/* ---------------- 批量导入 ---------------- */

function openImport() {
  openModal({
    title: "批量导入账号",
    icon: "import",
    iconType: "brand",
    wide: true,
    body:
      '<p class="m-desc" style="margin-bottom:12px">每行一个账号 ID。单次最多 500 个（POST /v1/admin/accounts/import，幂等 upsert）。</p>' +
      '<textarea class="textarea" id="imp-text" style="min-height:150px;font-family:Consolas,monospace" placeholder="u_20001&#10;u_20002"></textarea>' +
      '<div class="hint fs11 text3 mt8">已存在的账号会被恢复为正常状态（active）。</div>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "开始导入",
        type: "btn-primary",
        icon: "upload",
        onClick: async (c) => {
          const text = (document.getElementById("imp-text") as HTMLTextAreaElement)?.value || "";
          const ids = text
            .split("\n")
            .map((s) => s.trim().split(",")[0].trim())
            .filter(Boolean);
          if (!ids.length) {
            toast("请先粘贴账号清单", "error");
            return;
          }
          if (ids.length > 500) {
            toast("单次最多 500 个账号", "error");
            return;
          }
          const res = await importAccounts(ids);
          if (res.code === 0) {
            c();
            toast(`成功导入 ${ids.length} 个账号`);
            reload();
          } else {
            toast(res.msg || "导入失败", "error");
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
        <h1>用户管理</h1>
        <p>账号查询、资料维护、设备与标签管理，支持批量导入与失效踢人</p>
      </div>
      <div class="page-actions">
        <button class="btn btn-ghost" id="u-export" @click="toast('用户清单导出能力待建设', 'info')">
          <span v-html="iconSVG('download', 15)"></span>导出
        </button>
        <button class="btn btn-primary" id="u-import" @click="openImport">
          <span v-html="iconSVG('import', 15)"></span>批量导入账号
        </button>
      </div>
    </div>
    <div class="table-card">
      <div class="filter-bar">
        <span class="fb-search">
          <span v-html="iconSVG('search', 14)"></span>
          <input
            id="u-q"
            placeholder="搜索用户 ID"
            :value="state.q"
            @input="onQInput(($event.target as HTMLInputElement).value)"
          />
        </span>
        <select class="fb-select" id="u-status" v-model="state.status" @change="undefined">
          <option value="all">全部状态</option>
          <option value="normal">正常</option>
          <option value="banned">已封禁</option>
        </select>
        <select class="fb-select" id="u-online" v-model="state.online">
          <option value="all">在线 + 离线</option>
          <option value="online">仅在线</option>
          <option value="offline">仅离线</option>
        </select>
        <span class="fb-right">
          <button class="btn btn-ghost btn-sm" id="u-refresh" @click="reload(); toast('列表已刷新', 'info')">
            <span v-html="iconSVG('refresh', 13)"></span>刷新
          </button>
        </span>
      </div>
      <div id="user-table-box">
        <div class="empty" v-if="loading"><b>加载中…</b></div>
        <template v-else-if="filtered().length">
          <div class="table-scroll">
            <table class="tbl">
              <thead>
                <tr>
                  <th>用户</th>
                  <th>状态</th>
                  <th>标签</th>
                  <th>注册时间</th>
                  <th>最后更新</th>
                  <th style="text-align: right">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr class="clickable" v-for="u in filtered()" :key="u.user_id" @click="openDetail(u.user_id)">
                  <td v-html="userCell({ user_id: u.user_id, online: u.online }, true)"></td>
                  <td v-html="statusBadge(u)"></td>
                  <td>
                    <template v-if="u.tags.length">
                      <span class="tag" v-for="t in u.tags" :key="t" style="margin-right: 4px">{{ t }}</span>
                    </template>
                    <span class="text3" v-else>-</span>
                  </td>
                  <td class="text2 fs12 num">{{ fmtDate(u.created_at) }}</td>
                  <td class="text2 fs12">{{ u.updated_at ? timeAgo(u.updated_at) : "-" }}</td>
                  <td>
                    <div class="td-actions">
                      <button class="link-btn" @click.stop="openDetail(u.user_id)">
                        <span v-html="iconSVG('eye', 13)"></span>详情
                      </button>
                      <button
                        class="link-btn warn"
                        :disabled="!u.online"
                        :style="!u.online ? 'opacity:.35' : ''"
                        @click.stop="kickUser(u)"
                      >
                        <span v-html="iconSVG('kick', 13)"></span>踢下线
                      </button>
                      <button class="link-btn" v-if="u.status === 'disabled'" @click.stop="unbanUser(u)">
                        <span v-html="iconSVG('checkCircle', 13)"></span>解封
                      </button>
                      <button class="link-btn danger" v-else @click.stop="banUser(u)">
                        <span v-html="iconSVG('ban', 13)"></span>封禁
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
        <div class="empty" v-else v-html="emptyHTML('未找到匹配用户', '尝试调整搜索关键词或筛选条件')"></div>
      </div>
    </div>
  </div>
</template>
