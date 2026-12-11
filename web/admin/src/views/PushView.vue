<!--
  推送运营页：活动管理（触达漏斗）/ 用户标签 / 推送设备。
  1:1 还原设计稿 push.js；数据源 /v1/admin/push/*。
  说明：点击唤起数据无后端字段，漏斗仅展示 目标→已发送→成功触达 三步。
-->
<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";

import { iconSVG } from "@/icons";
import { badge, descGrid, userCell } from "@/ui/dom";
import { openDrawer } from "@/ui/drawer";
import { confirmModal, openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtNum, fmtWan, timeAgo } from "@/utils/format";
import {
  createCampaign,
  getTagStats,
  listCampaigns,
  listPushDevices,
  unbindPushDevice,
  type CampaignItem,
  type PushDevice,
  type TagStat,
} from "@/api/admin";
import { useSessionStore } from "@/stores/session";

const store = useSessionStore();
const state = reactive({ tab: "campaign" as "campaign" | "tags" | "devices" });

/* ---------------- 推送活动 ---------------- */

const campaigns = ref<CampaignItem[]>([]);
const loading = ref(false);
const page = ref(1);
const cursors = ref<string[]>([""]);
const hasMore = ref(false);

function campStatusBadge(s: string): string {
  switch (s) {
    case "running":
      return badge("success", "推送中");
    case "done":
      return badge("neutral", "已完成");
    case "pending":
      return badge("warning", "排队中");
    case "failed":
      return badge("danger", "失败");
    case "cancelled":
      return badge("neutral", "已取消");
    default:
      return badge("warning", s || "草稿");
  }
}

/** audienceText 目标人群描述。 */
function audienceText(cp: CampaignItem): string {
  if (cp.audience_type === "tag") return "标签圈选";
  return cp.online_only ? "在线用户" : "全部用户";
}

async function loadPage(p: number) {
  loading.value = true;
  try {
    const res = await listCampaigns(cursors.value[p - 1] || "", 10);
    if (res.code !== 0) {
      toast(res.msg || "加载推送活动失败", "error");
      return;
    }
    campaigns.value = res.data?.campaigns || [];
    hasMore.value = !!res.data?.has_more;
    page.value = p;
  } catch (e) {
    toast("加载推送活动失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    loading.value = false;
  }
}

function nextPage() {
  if (!hasMore.value || !campaigns.value.length) return;
  cursors.value[page.value] = campaigns.value[campaigns.value.length - 1].campaign_id;
  loadPage(page.value + 1);
}

function prevPage() {
  if (page.value > 1) loadPage(page.value - 1);
}

/** arriveRate 触达率 = (sent-fail)/sent。 */
function arriveRate(cp: CampaignItem): string {
  if (!cp.sent_count) return "-";
  const ok = Math.max(0, cp.sent_count - cp.fail_count);
  return ((ok / cp.sent_count) * 100).toFixed(1) + "%";
}

/* 活动漏斗详情 */
function openCampaign(cp: CampaignItem) {
  const arrived = Math.max(0, cp.sent_count - cp.fail_count);
  const steps = [
    { label: "目标用户", val: cp.total_targets, pct: 100 },
    {
      label: "已发送",
      val: cp.sent_count,
      pct: cp.total_targets ? Math.round((cp.sent_count / cp.total_targets) * 100) : 0,
    },
    {
      label: "成功触达",
      val: arrived,
      pct: cp.total_targets ? Math.round((arrived / cp.total_targets) * 100) : 0,
    },
    // TODO(S17): 点击唤起无后端字段，漏斗止于成功触达
  ];
  const body =
    '<div class="drawer-hero"><span class="sc-icon" style="width:52px;height:52px;background:var(--brand-grad)">' +
    iconSVG("megaphone", 24) +
    "</span>" +
    `<div style="flex:1"><div class="dh-name">${esc(cp.title)}</div>` +
    `<div class="dh-id">${esc(cp.campaign_id)} · ${esc(audienceText(cp))} · 创建人 ${esc(cp.created_by)}</div>` +
    `<div class="dh-tags">${campStatusBadge(cp.status)}<span class="tag">创建于 ${timeAgo(cp.created_at)}</span></div></div></div>` +
    '<div class="sec-title">触达漏斗</div>' +
    '<div class="funnel">' +
    steps
      .map((s, i) => {
        const rate =
          i > 0 && steps[i - 1].val ? Math.round((s.val / steps[i - 1].val) * 1000) / 10 : null;
        return (
          `<div class="funnel-step"><div class="fs-label">${s.label} <b>${fmtNum(s.val)}</b>` +
          (rate !== null ? `<span class="funnel-rate">转化 ${rate}%</span>` : "") +
          `</div><div class="progress"><i style="width:${Math.min(100, s.pct)}%"></i></div></div>`
        );
      })
      .join("") +
    "</div>" +
    '<div class="sec-title">发送配置</div>' +
    descGrid([
      ["推送通道", "厂商通道 + 自建长连接"],
      ["仅在线用户", cp.online_only ? "是" : "否"],
      ["发送方", esc(cp.from_id)],
      ["完成时间", cp.finished_at ? timeAgo(cp.finished_at) : "-"],
      ["失败数", fmtNum(cp.fail_count)],
    ]);

  openDrawer({
    title: "推送活动详情",
    sub: "GET /v1/admin/push/campaigns/" + esc(cp.campaign_id),
    body,
    foot: `<button class="btn btn-ghost" id="cp-dup">${iconSVG("copy", 15)}复制为新活动</button>`,
    onMount(wrap, close) {
      const dup = wrap.querySelector("#cp-dup") as HTMLButtonElement | null;
      if (dup)
        dup.onclick = () => {
          close();
          openCreateCampaign(cp.title + "（副本）");
        };
    },
  });
}

/* 新建活动两步向导 */
function openCreateCampaign(presetTitle = "", presetTag = "") {
  let step = 1;
  const data = { name: presetTitle, audience: presetTag ? "tag" : "all", tag: presetTag, onlineOnly: false, desc: "" };

  function stepHTML(): string {
    if (step === 1) {
      return (
        `<div class="field"><label>活动名称<span class="req">*</span></label><input class="input" id="nc-name" placeholder="例如：春节召回推送" value="${esc(data.name)}"></div>` +
        `<div class="field"><label>目标人群</label><select class="select" id="nc-channel">` +
        `<option value="all"${data.audience === "all" ? " selected" : ""}>全部用户</option>` +
        `<option value="online"${data.audience === "online" ? " selected" : ""}>仅在线用户</option>` +
        `<option value="tag"${data.audience === "tag" ? " selected" : ""}>按标签圈选</option>` +
        `</select></div>` +
        `<div class="field" id="nc-tag-wrap" style="display:${data.audience === "tag" ? "block" : "none"}"><label>圈选标签（tags_and，英文逗号分隔）</label><input class="input" id="nc-tag" value="${esc(data.tag)}" placeholder="VIP,高活跃"></div>`
      );
    }
    return (
      `<div class="field"><label>推送标题<span class="req">*</span></label><input class="input" id="nc-ptitle" value="${esc(data.name)}"></div>` +
      `<div class="field"><label>推送内容<span class="req">*</span></label><textarea class="textarea" id="nc-content" placeholder="建议 40 字以内">${esc(data.desc)}</textarea></div>` +
      '<div class="field"><label>点击落地页</label><input class="input" id="nc-url" placeholder="app:// 或 https://"></div>'
    );
  }

  openModal({
    title: "新建推送活动 · 第 1 / 2 步",
    icon: "megaphone",
    iconType: "brand",
    body: '<div id="nc-body">' + stepHTML() + "</div>",
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "下一步",
        type: "btn-primary",
        icon: "arrowRight",
        onClick: () => {
          // 手动管理两步流程：在 onClick 外重新绑定（见下）
        },
      },
    ],
  });

  const mask = document.querySelector("#modal-root .modal-mask:last-child") as HTMLElement | null;
  if (!mask) return;
  const footBtns = mask.querySelectorAll(".modal-foot .btn");
  const nextBtn = footBtns[footBtns.length - 1] as HTMLButtonElement;
  const channelSel = () => mask.querySelector("#nc-channel") as HTMLSelectElement | null;
  // 第一步选择人群时联动标签输入框
  const bindStep1 = () => {
    const sel = channelSel();
    if (sel)
      sel.onchange = () => {
        const wrap = mask.querySelector("#nc-tag-wrap") as HTMLElement | null;
        if (wrap) wrap.style.display = sel.value === "tag" ? "block" : "none";
      };
  };
  bindStep1();
  nextBtn.onclick = async () => {
    if (step === 1) {
      data.name = (mask.querySelector("#nc-name") as HTMLInputElement)?.value.trim() || "";
      const ch = channelSel()?.value || "all";
      data.audience = ch;
      data.onlineOnly = ch === "online";
      data.tag = (mask.querySelector("#nc-tag") as HTMLInputElement)?.value.trim() || "";
      if (!data.name) {
        toast("请填写活动名称", "error");
        return;
      }
      if (ch === "tag" && !data.tag) {
        toast("请填写圈选标签", "error");
        return;
      }
      step = 2;
      const h3 = mask.querySelector(".modal-head h3");
      if (h3) h3.textContent = "新建推送活动 · 第 2 / 2 步";
      const body = mask.querySelector("#nc-body");
      if (body) body.innerHTML = stepHTML();
      nextBtn.innerHTML = iconSVG("send", 15) + "创建并推送";
    } else {
      const ptitle = (mask.querySelector("#nc-ptitle") as HTMLInputElement)?.value.trim() || data.name;
      const content = (mask.querySelector("#nc-content") as HTMLTextAreaElement)?.value.trim() || "";
      const url = (mask.querySelector("#nc-url") as HTMLInputElement)?.value.trim() || "";
      if (!content) {
        toast("请填写推送内容", "error");
        return;
      }
      const body: Parameters<typeof createCampaign>[0] = {
        title: data.name,
        from_id: store.session.adminUser || "administrator",
        online_only: data.audience === "online",
        content: { title: ptitle, desc: content, data: url ? { url } : {} },
      };
      if (data.audience === "tag") {
        body.condition = {
          tags_and: data.tag.split(",").map((s) => s.trim()).filter(Boolean),
          tags_or: [],
          tags_not: [],
        };
      }
      const res = await createCampaign(body);
      if (res.code === 0) {
        (mask.querySelector("[data-close]") as HTMLButtonElement)?.click();
        toast(`活动「${data.name}」已创建并开始推送`);
        cursors.value = [""];
        loadPage(1);
      } else {
        toast(res.msg || "创建失败", "error");
      }
    }
  };
}

/* ---------------- 用户标签 ---------------- */

const tagStats = ref<TagStat[]>([]);
const tagsLoading = ref(false);

async function loadTags() {
  tagsLoading.value = true;
  try {
    const res = await getTagStats();
    if (res.code === 0) {
      tagStats.value = (res.data?.tags || []).slice().sort((a, b) => b.count - a.count);
    } else {
      toast(res.msg || "加载标签统计失败", "error");
    }
  } catch (e) {
    toast("加载标签统计失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    tagsLoading.value = false;
  }
}

function maxTagCount(): number {
  return Math.max(1, ...tagStats.value.map((t) => t.count));
}

/* ---------------- 推送设备 ---------------- */

const deviceUID = ref("");
const devices = ref<PushDevice[]>([]);
const devicesLoading = ref(false);

async function loadDevices() {
  if (!deviceUID.value.trim()) {
    toast("请输入用户 ID", "error");
    return;
  }
  devicesLoading.value = true;
  try {
    const res = await listPushDevices(deviceUID.value.trim());
    if (res.code === 0) {
      devices.value = res.data?.devices || [];
    } else {
      toast(res.msg || "查询设备失败", "error");
    }
  } catch (e) {
    toast("查询设备失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    devicesLoading.value = false;
  }
}

function unbind(d: PushDevice) {
  confirmModal({
    title: "解绑推送设备",
    icon: "trash",
    desc: `确认解绑设备 <b class="mono">${esc(d.device_id)}</b>？解绑后该设备将不再接收离线推送。`,
    okText: "确认解绑",
    async onOk() {
      const res = await unbindPushDevice(deviceUID.value.trim(), d.device_id);
      if (res.code === 0) {
        devices.value = devices.value.filter((x) => x.device_id !== d.device_id);
        toast("设备推送已解绑");
      } else {
        toast(res.msg || "解绑失败", "error");
      }
    },
  });
}

function switchTab(tab: "campaign" | "tags" | "devices") {
  state.tab = tab;
  if (tab === "tags" && !tagStats.value.length) loadTags();
}

onMounted(() => {
  loadPage(1);
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>推送运营</h1>
        <p>全员 / 标签化推送活动、用户分群与推送设备通道管理</p>
      </div>
      <div class="page-actions">
        <div class="seg" id="push-seg">
          <button :class="{ active: state.tab === 'campaign' }" @click="switchTab('campaign')">推送活动</button>
          <button :class="{ active: state.tab === 'tags' }" @click="switchTab('tags')">用户标签</button>
          <button :class="{ active: state.tab === 'devices' }" @click="switchTab('devices')">推送设备</button>
        </div>
        <button class="btn btn-primary" id="push-create" @click="openCreateCampaign()">
          <span v-html="iconSVG('plus', 15)"></span>新建推送活动
        </button>
      </div>
    </div>

    <!-- 推送活动 -->
    <div id="push-body" v-if="state.tab === 'campaign'">
      <div class="table-card">
        <div class="empty" v-if="loading"><b>加载中…</b></div>
        <template v-else-if="campaigns.length">
          <div class="table-scroll">
            <table class="tbl">
              <thead>
                <tr>
                  <th>活动</th>
                  <th>目标人群</th>
                  <th>状态</th>
                  <th class="num">目标</th>
                  <th class="num">已发送</th>
                  <th class="num">触达率</th>
                  <th>创建</th>
                  <th style="text-align: right">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr class="clickable" v-for="cp in campaigns" :key="cp.campaign_id" @click="openCampaign(cp)">
                  <td>
                    <div class="td-main">{{ cp.title }}</div>
                    <div class="td-sub mono">{{ cp.campaign_id }}</div>
                  </td>
                  <td><span class="tag">{{ audienceText(cp) }}</span></td>
                  <td v-html="campStatusBadge(cp.status)"></td>
                  <td class="num">{{ fmtWan(cp.total_targets) }}</td>
                  <td class="num">{{ fmtWan(cp.sent_count) }}</td>
                  <td class="num fw6">{{ arriveRate(cp) }}</td>
                  <td class="text2 fs12">{{ timeAgo(cp.created_at) }} · {{ cp.created_by }}</td>
                  <td>
                    <div class="td-actions">
                      <button class="link-btn" @click.stop="openCampaign(cp)">
                        <span v-html="iconSVG('eye', 13)"></span>详情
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
        <div class="empty" v-else><b>暂无推送活动</b><i>点击右上角新建推送活动</i></div>
      </div>
    </div>

    <!-- 用户标签 -->
    <div id="push-body" v-else-if="state.tab === 'tags'">
      <div class="empty" v-if="tagsLoading"><b>加载中…</b></div>
      <template v-else>
        <div class="stat-grid" style="grid-template-columns: repeat(auto-fit, minmax(210px, 1fr))" v-if="tagStats.length">
          <div class="stat-card" v-for="t in tagStats" :key="t.name">
            <div class="sc-top"><span class="sc-label">{{ t.name }}</span></div>
            <div class="sc-value">{{ fmtNum(t.count) }}</div>
            <div class="sc-foot">
              <div class="progress thin" style="flex: 1">
                <i :style="{ width: Math.round((t.count / maxTagCount()) * 100) + '%' }"></i>
              </div>
              <span>{{ Math.round((t.count / maxTagCount()) * 100) }}%</span>
            </div>
            <div class="mt8">
              <button class="btn btn-ghost btn-sm" @click="openCreateCampaign('', t.name)">
                <span v-html="iconSVG('megaphone', 13)"></span>圈选推送
              </button>
            </div>
          </div>
        </div>
        <div class="empty" v-else><b>暂无标签数据</b><i>在用户管理详情页为用户打标后展示</i></div>
        <div class="card" style="margin-top: 14px">
          <div class="card-body text3 fs12">
            <span v-html="iconSVG('info', 14)"></span>
            标签通过 PUT /v1/admin/users/{user_id}/tags 维护，可在用户管理详情页为用户打标；推送活动可按标签组合圈选目标人群。
          </div>
        </div>
      </template>
    </div>

    <!-- 推送设备 -->
    <div id="push-body" v-else>
      <div class="table-card">
        <div class="filter-bar">
          <span class="fb-search">
            <span v-html="iconSVG('search', 14)"></span>
            <input v-model="deviceUID" placeholder="输入用户 ID 查询其推送设备" @keyup.enter="loadDevices" />
          </span>
          <button class="btn btn-primary btn-sm" @click="loadDevices">
            <span v-html="iconSVG('search', 13)"></span>查询
          </button>
          <span class="fb-right text3 fs12">厂商通道：APNs / FCM / 小米 / 华为 / OPPO / vivo</span>
        </div>
        <div class="empty" v-if="devicesLoading"><b>查询中…</b></div>
        <div class="table-scroll" v-else-if="devices.length">
          <table class="tbl">
            <thead>
              <tr>
                <th>设备 ID</th>
                <th>所属用户</th>
                <th>平台</th>
                <th>厂商通道</th>
                <th>更新时间</th>
                <th style="text-align: right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="d in devices" :key="d.device_id">
                <td class="mono">{{ d.device_id }}</td>
                <td v-html="userCell({ user_id: deviceUID.trim() })"></td>
                <td><span class="tag">{{ d.platform || "-" }}</span></td>
                <td v-html="badge('success', d.vendor || '已绑定', true)"></td>
                <td class="text2 fs12">{{ d.updated_at ? timeAgo(d.updated_at) : "-" }}</td>
                <td>
                  <div class="td-actions">
                    <button class="link-btn danger" @click="unbind(d)">
                      <span v-html="iconSVG('trash', 13)"></span>解绑
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="empty" v-else><b>暂无设备</b><i>输入用户 ID 查询其绑定的推送设备</i></div>
      </div>
    </div>
  </div>
</template>
