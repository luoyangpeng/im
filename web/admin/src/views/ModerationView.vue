<!--
  内容审核页：命中记录工作台（双栏）/ 敏感词库 / 审核策略。
  1:1 还原设计稿 moderation.js；数据源 /v1/admin/moderation/*。
  说明：命中「放行/警告」无后端处置接口，按钮为占位提示；封禁走 accounts/invalidate（真实）。
-->
<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";

import { iconSVG } from "@/icons";
import { avatarHTML, badge, descGrid, emptyHTML } from "@/ui/dom";
import { confirmModal, openModal } from "@/ui/modal";
import { toast } from "@/ui/toast";
import { esc, fmtTime, timeAgo } from "@/utils/format";
import {
  getModerationStrategy,
  invalidateAccount,
  listModerationHits,
  listModerationWords,
  revokeMessage,
  saveModerationStrategy,
  saveModerationWords,
  type ModerationHit,
  type ModerationStrategy,
  type ModerationWord,
} from "@/api/admin";

const state = reactive({ tab: "hits" as "hits" | "words" | "strategy", filter: "all" });

/* ---------------- 命中记录工作台 ---------------- */

const hits = ref<ModerationHit[]>([]);
const hitsLoading = ref(false);
const selID = ref<number | null>(null);

/** levelOf 由机审动作派生风险等级（block→高危，review→中危，其余→低危）。 */
function levelOf(h: ModerationHit): "high" | "mid" | "low" {
  if (h.action === "block" || h.action === "blocked") return "high";
  if (h.action === "review") return "mid";
  return "low";
}

function levelBadge(l: "high" | "mid" | "low"): string {
  return l === "high"
    ? badge("danger", "高危", true)
    : l === "mid"
      ? badge("warning", "中危", true)
      : badge("info", "低危", true);
}

function hitStatusBadge(h: ModerationHit): string {
  if (h.action === "review") return badge("warning", "待人工复核");
  if (h.action === "block" || h.action === "blocked") return badge("danger", "已拦截");
  return badge("success", "已放行");
}

function hitWord(h: ModerationHit): string {
  return h.labels?.length ? h.labels[0] : h.scene || "命中";
}

function hitScene(h: ModerationHit): string {
  return (h.chat_type === "group" ? "群聊" : "单聊") + (h.target_id ? " · " + h.target_id : "");
}

const filteredHits = computed(() =>
  hits.value.filter((h) => {
    if (state.filter === "pending") return h.action === "review";
    if (state.filter === "blocked") return h.action === "block" || h.action === "blocked";
    return true;
  }),
);

const pendingCnt = computed(() => hits.value.filter((h) => h.action === "review").length);

const current = computed(
  () => filteredHits.value.find((h) => h.id === selID.value) || filteredHits.value[0] || null,
);

async function loadHits() {
  hitsLoading.value = true;
  try {
    const res = await listModerationHits("", 50);
    if (res.code === 0) {
      hits.value = res.data?.hits || [];
      if (!selID.value && hits.value.length) selID.value = hits.value[0].id;
    } else {
      toast(res.msg || "加载命中记录失败", "error");
    }
  } catch (e) {
    toast("加载命中记录失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    hitsLoading.value = false;
  }
}

function selectHit(h: ModerationHit) {
  selID.value = h.id;
}

function onRelease(h: ModerationHit) {
  // TODO(S17): 命中放行无后端处置接口，占位提示
  toast("放行能力待后端建设（当前命中仅记录机审结果）", "info");
  void h;
}

function onRevokeWarn(h: ModerationHit) {
  confirmModal({
    title: "撤回并警告",
    icon: "revoke",
    desc: `将强制撤回消息 <b class="mono">${esc(h.msg_id)}</b>（撤回为真实操作；违规警告通知能力待后端建设）。`,
    okText: "确认撤回",
    async onOk() {
      const res = await revokeMessage(h.msg_id, h.chat_type);
      if (res.code === 0) {
        toast("消息已撤回（警告通知能力待后端建设）", "warn");
      } else {
        toast(res.msg || "撤回失败", "error");
      }
    },
  });
}

function onBan(h: ModerationHit) {
  confirmModal({
    title: "封禁发送者",
    icon: "ban",
    desc: `确认封禁 <b>${esc(h.from_id)}</b>？该用户命中「${esc(hitWord(h))}」类目敏感词。`,
    okText: "确认封禁",
    async onOk() {
      const res = await invalidateAccount(h.from_id, true);
      if (res.code === 0) {
        toast(`${h.from_id} 已被封禁`, "warn");
      } else {
        toast(res.msg || "封禁失败", "error");
      }
    },
  });
}

/* ---------------- 敏感词库 ---------------- */

const words = ref<ModerationWord[]>([]);
const wordsLoading = ref(false);

/** wordLevel 由处置动作派生等级（block→高危，replace→低危）。 */
function wordLevel(w: ModerationWord): "high" | "low" {
  return w.action === "replace" ? "low" : "high";
}

const wordCats = computed(() => {
  const cats = new Map<string, ModerationWord[]>();
  for (const w of words.value) {
    const key = w.label || "default";
    if (!cats.has(key)) cats.set(key, []);
    cats.get(key)!.push(w);
  }
  return Array.from(cats.entries());
});

async function loadWords() {
  wordsLoading.value = true;
  try {
    const all: ModerationWord[] = [];
    let cursor = "";
    // 词库规模有限，循环拉取全部页（游标 = 上一页末词条）
    for (let i = 0; i < 20; i++) {
      const res = await listModerationWords(cursor, 200);
      if (res.code !== 0) {
        toast(res.msg || "加载词库失败", "error");
        return;
      }
      const batch = res.data?.words || [];
      all.push(...batch);
      if (!res.data?.has_more || !batch.length) break;
      cursor = batch[batch.length - 1].word;
    }
    words.value = all;
  } catch (e) {
    toast("加载词库失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    wordsLoading.value = false;
  }
}

function delWord(w: ModerationWord) {
  confirmModal({
    title: "删除词条",
    icon: "trash",
    desc: `确认删除词条 <b>${esc(w.word)}</b>？删除后全端词库热更新即时生效。`,
    okText: "确认删除",
    async onOk() {
      const res = await saveModerationWords("delete", [
        { word: w.word, match_mode: w.match_mode, label: w.label, action: w.action, enabled: w.enabled },
      ]);
      if (res.code === 0) {
        words.value = words.value.filter((x) => x.word !== w.word);
        toast(`词条「${w.word}」已删除`);
      } else {
        toast(res.msg || "删除失败", "error");
      }
    },
  });
}

function openAddWord() {
  openModal({
    title: "新增敏感词",
    icon: "plus",
    iconType: "brand",
    body:
      '<div class="field"><label>词条<span class="req">*</span></label><input class="input" id="nw-word" placeholder="输入敏感词"></div>' +
      '<div class="form-row"><div class="field"><label>所属类目</label><select class="select" id="nw-cat"><option>违规营销</option><option>诈骗引流</option><option>金融风险</option><option>游戏违规</option><option>政治敏感</option><option>default</option></select></div>' +
      '<div class="field"><label>风险等级</label><select class="select" id="nw-action"><option value="block">高危（直接拦截）</option><option value="replace">低危（替换为 *）</option></select></div></div>' +
      '<div class="field"><label>匹配方式</label><select class="select" id="nw-mode"><option value="fuzzy">模糊匹配</option><option value="exact">精确匹配</option></select></div>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "添加词条",
        type: "btn-primary",
        icon: "check",
        onClick: async (c) => {
          const word = (document.getElementById("nw-word") as HTMLInputElement)?.value.trim() || "";
          const label = (document.getElementById("nw-cat") as HTMLSelectElement)?.value || "default";
          const action = (document.getElementById("nw-action") as HTMLSelectElement)?.value || "block";
          const mode = (document.getElementById("nw-mode") as HTMLSelectElement)?.value || "fuzzy";
          if (!word) {
            toast("请输入词条", "error");
            return;
          }
          const res = await saveModerationWords("upsert", [
            { word, match_mode: mode, label, action, enabled: true },
          ]);
          if (res.code === 0) {
            c();
            toast(`词条「${word}」已生效（全端词库热更新）`);
            await loadWords();
          } else {
            toast(res.msg || "添加失败", "error");
          }
        },
      },
    ],
  });
}

function openImportWords() {
  openModal({
    title: "批量导入词条",
    icon: "upload",
    iconType: "brand",
    wide: true,
    body:
      '<p class="m-desc" style="margin-bottom:12px">每行一个词条，格式：<b>词条,类目,动作</b>（动作 block/replace，可省略默认 block）。</p>' +
      '<textarea class="textarea" id="wi-text" style="min-height:150px;font-family:Consolas,monospace" placeholder="刷单返利,诈骗引流,block&#10;兼职打字员,违规营销,replace"></textarea>',
    actions: [
      { text: "取消", onClick: (c) => c() },
      {
        text: "开始导入",
        type: "btn-primary",
        icon: "upload",
        onClick: async (c) => {
          const text = (document.getElementById("wi-text") as HTMLTextAreaElement)?.value || "";
          const items = text
            .split("\n")
            .map((ln) => ln.trim())
            .filter(Boolean)
            .map((ln) => {
              const p = ln.split(",");
              return {
                word: (p[0] || "").trim(),
                label: (p[1] || "default").trim() || "default",
                action: (p[2] || "block").trim() === "replace" ? "replace" : "block",
                match_mode: "fuzzy",
                enabled: true,
              };
            })
            .filter((x) => x.word);
          if (!items.length) {
            toast("请先粘贴词条清单", "error");
            return;
          }
          const res = await saveModerationWords("upsert", items);
          if (res.code === 0) {
            c();
            toast(`成功导入 ${items.length} 个词条`);
            await loadWords();
          } else {
            toast(res.msg || "导入失败", "error");
          }
        },
      },
    ],
  });
}

/* ---------------- 审核策略 ---------------- */

const strategy = ref<ModerationStrategy | null>(null);
const strategyLoading = ref(false);

interface StrategyRow {
  key: string;
  name: string;
  desc: string;
  scope: string;
  get: () => boolean;
  set: (v: boolean) => void;
}

const strategyRows = computed<StrategyRow[]>(() => {
  const st = strategy.value;
  if (!st) return [];
  return [
    {
      key: "enabled",
      name: "内容审核总开关",
      desc: "停用后全部消息不再送审",
      scope: "全部场景",
      get: () => st.enabled !== false,
      set: (v) => (st.enabled = v),
    },
    {
      key: "text",
      name: "文本涉敏拦截",
      desc: "命中敏感词即拦截并上报",
      scope: "单聊 + 群聊",
      get: () => st.sync?.text_keyword !== false,
      set: (v) => (st.sync = { ...st.sync, text_keyword: v }),
    },
    {
      key: "image",
      name: "图片鉴黄 / 暴恐识别",
      desc: "异步送检图片内容，置信度超阈值自动拦截",
      scope: "群聊",
      get: () => st.async?.image !== false,
      set: (v) => (st.async = { ...st.async, image: v }),
    },
    {
      key: "audio",
      name: "语音转写审核",
      desc: "语音消息 ASR 转写后走文本策略",
      scope: "单聊 + 群聊",
      get: () => st.async?.audio !== false,
      set: (v) => (st.async = { ...st.async, audio: v }),
    },
    {
      key: "video",
      name: "视频抽帧审核",
      desc: "抽帧送检，异步处理",
      scope: "群聊",
      get: () => st.async?.video === true,
      set: (v) => (st.async = { ...st.async, video: v }),
    },
    {
      key: "regex",
      name: "链接风险识别",
      desc: "正则规则识别钓鱼 / 赌博短链",
      scope: "全部场景",
      get: () => st.sync?.regex_rules === true,
      set: (v) => (st.sync = { ...st.sync, regex_rules: v }),
    },
  ];
});

async function loadStrategy() {
  strategyLoading.value = true;
  try {
    const res = await getModerationStrategy();
    if (res.code === 0 && res.data) {
      strategy.value = res.data;
    } else {
      toast(res.msg || "加载审核策略失败", "error");
    }
  } catch (e) {
    toast("加载审核策略失败：" + (e instanceof Error ? e.message : String(e)), "error");
  } finally {
    strategyLoading.value = false;
  }
}

function toggleStrategy(row: StrategyRow) {
  row.set(!row.get());
  toast(`策略「${row.name}」已${row.get() ? "启用" : "停用"}（保存后生效）`, row.get() ? "success" : "warn");
}

async function saveStrategy() {
  const st = strategy.value;
  if (!st) return;
  const res = await saveModerationStrategy(st);
  if (res.code === 0) {
    toast("审核策略已保存，实时生效");
    await loadStrategy();
  } else {
    toast(res.msg || "保存失败", "error");
  }
}

function switchTab(tab: "hits" | "words" | "strategy") {
  state.tab = tab;
  if (tab === "words" && !words.value.length) loadWords();
  if (tab === "strategy" && !strategy.value) loadStrategy();
}

onMounted(() => {
  loadHits();
});
</script>

<template>
  <div>
    <div class="page-head">
      <div class="page-title">
        <h1>内容审核</h1>
        <p>机审命中复核、敏感词库维护与多模态审核策略配置</p>
      </div>
      <div class="page-actions">
        <div class="seg" id="mod-seg">
          <button :class="{ active: state.tab === 'hits' }" @click="switchTab('hits')">
            命中记录{{ pendingCnt ? " · " + pendingCnt : "" }}
          </button>
          <button :class="{ active: state.tab === 'words' }" @click="switchTab('words')">敏感词库</button>
          <button :class="{ active: state.tab === 'strategy' }" @click="switchTab('strategy')">审核策略</button>
        </div>
      </div>
    </div>

    <!-- 命中记录工作台 -->
    <div id="mod-body" v-if="state.tab === 'hits'">
      <div class="mod-layout">
        <div class="card">
          <div class="card-head">
            <span class="card-title">
              <span v-html="iconSVG('shield', 16)"></span>命中队列<span class="sub">{{ filteredHits.length }} 条</span>
            </span>
            <select class="fb-select" id="md-filter" style="height: 29px; font-size: 12px" v-model="state.filter">
              <option value="all">全部</option>
              <option value="pending">待复核 ({{ pendingCnt }})</option>
              <option value="blocked">已拦截</option>
            </select>
          </div>
          <div class="mod-list">
            <div class="empty" v-if="hitsLoading"><b>加载中…</b></div>
            <template v-else-if="filteredHits.length">
              <div
                class="mod-item"
                :class="{ sel: current && h.id === current.id }"
                v-for="h in filteredHits"
                :key="h.id"
                @click="selectHit(h)"
              >
                <div class="mi-top">
                  <span class="mi-word">{{ hitWord(h) }}</span>
                  <span v-html="levelBadge(levelOf(h))"></span>
                  <span style="margin-left: auto">
                    <span class="badge badge-warning no-dot" v-if="h.action === 'review'">待复核</span>
                  </span>
                </div>
                <div class="mi-content">{{ h.detail || h.msg_id }}</div>
                <div class="mi-meta">
                  <span>{{ h.from_id }}</span>
                  <span>{{ hitScene(h) }}</span>
                  <span>{{ timeAgo(h.created_at) }}</span>
                </div>
              </div>
            </template>
            <div v-else v-html="emptyHTML('该筛选下暂无命中记录')"></div>
          </div>
        </div>
        <div class="card">
          <div class="card-head">
            <span class="card-title"><span v-html="iconSVG('eye', 16)"></span>复核详情</span>
          </div>
          <div class="card-body" v-if="current">
            <div class="flex between mb14">
              <div class="flex gap10">
                <span v-html="avatarHTML(current.from_id, { seed: current.from_id, size: 'lg' })"></span>
                <div>
                  <div class="fw7" style="font-size: 15px">
                    {{ current.from_id }} <span class="text3 fs12 fw6">{{ current.from_id }}</span>
                  </div>
                  <div class="fs11 text3" style="margin-top: 2px">
                    {{ hitScene(current) }} · {{ fmtTime(current.created_at, true) }} · hit_{{ current.id }}
                  </div>
                </div>
              </div>
              <span v-html="hitStatusBadge(current)"></span>
            </div>
            <div class="sec-title">命中内容</div>
            <div class="mod-detail-content">
              <span class="c-danger fw7">{{ hitWord(current) }}</span>
              <span class="text2"> · {{ current.detail || "（消息正文需通过消息管理按 msg_id 查询）" }}</span>
            </div>
            <div class="sec-title">命中信息</div>
            <div v-html="descGrid([
              ['命中词', '<span class=\'c-danger fw7\'>' + esc(hitWord(current)) + '</span>'],
              ['所属类目', esc((current.labels || []).join('、') || 'default')],
              ['风险等级', levelOf(current) === 'high' ? '高危' : levelOf(current) === 'mid' ? '中危' : '低危'],
              ['机审动作', current.action === 'review' ? '转人工复核' : '自动拦截'],
              ['消息 ID', '<span class=\'mono\'>' + esc(current.msg_id) + '</span>'],
            ])"></div>
            <div class="sec-title">人工处置</div>
            <div class="flex gap10" style="flex-wrap: wrap">
              <button class="btn btn-success" id="md-release" @click="onRelease(current)">
                <span v-html="iconSVG('checkCircle', 15)"></span>放行消息
              </button>
              <button class="btn btn-ghost" id="md-revoke" @click="onRevokeWarn(current)">
                <span v-html="iconSVG('revoke', 15)"></span>撤回并警告
              </button>
              <button class="btn btn-danger" id="md-ban" @click="onBan(current)">
                <span v-html="iconSVG('ban', 15)"></span>封禁发送者
              </button>
            </div>
          </div>
          <div class="card-body" v-else v-html="emptyHTML('暂无命中记录')"></div>
        </div>
      </div>
    </div>

    <!-- 敏感词库 -->
    <div id="mod-body" v-else-if="state.tab === 'words'">
      <div class="card">
        <div class="card-head">
          <span class="card-title">
            <span v-html="iconSVG('database', 16)"></span>敏感词库<span class="sub">共 {{ words.length }} 个词条 · POST /v1/admin/moderation/words</span>
          </span>
          <div class="card-extra">
            <button class="btn btn-ghost btn-sm" id="wd-import" @click="openImportWords">
              <span v-html="iconSVG('upload', 13)"></span>批量导入
            </button>
            <button class="btn btn-primary btn-sm" id="wd-add" @click="openAddWord">
              <span v-html="iconSVG('plus', 13)"></span>新增词条
            </button>
          </div>
        </div>
        <div class="card-body">
          <div class="empty" v-if="wordsLoading"><b>加载中…</b></div>
          <template v-else-if="wordCats.length">
            <template v-for="[cat, list] in wordCats" :key="cat">
              <div class="sec-title">{{ cat }}（{{ list.length }}）</div>
              <div class="flex gap6" style="flex-wrap: wrap; margin-bottom: 6px">
                <span class="word-chip" v-for="w in list" :key="w.word" :style="!w.enabled ? 'opacity:.45' : ''">
                  <span class="lvl" :class="wordLevel(w)"></span>{{ w.word }}
                  <span class="text3 fs11">{{ w.match_mode === "exact" ? "精确" : "模糊" }}</span>
                  <span class="tag-x" style="cursor: pointer" @click="delWord(w)" v-html="iconSVG('close', 10)"></span>
                </span>
              </div>
            </template>
          </template>
          <div v-else v-html="emptyHTML('词库为空', '点击右上角新增词条')"></div>
        </div>
      </div>
    </div>

    <!-- 审核策略 -->
    <div id="mod-body" v-else>
      <div class="card">
        <div class="card-head">
          <span class="card-title">
            <span v-html="iconSVG('settings', 16)"></span>审核策略<span class="sub">POST /v1/admin/moderation/strategies · 保存后实时生效</span>
          </span>
          <div class="card-extra">
            <button class="btn btn-primary btn-sm" @click="saveStrategy" :disabled="!strategy">
              <span v-html="iconSVG('check', 13)"></span>保存策略
            </button>
          </div>
        </div>
        <div class="card-body" style="padding-top: 4px" v-if="strategy">
          <div class="switch-row" style="border-bottom: 1px dashed var(--border)" v-for="row in strategyRows" :key="row.key">
            <div class="sr-meta">
              <b>{{ row.name }}</b>
              <i>{{ row.desc }} · 适用范围：{{ row.scope }}</i>
            </div>
            <div class="flex gap10">
              <span v-html="row.get() ? badge('success', '生效中', true) : badge('neutral', '已停用', true)"></span>
              <span class="switch" :class="{ on: row.get() }" @click="toggleStrategy(row)"></span>
            </div>
          </div>
          <div class="sec-title">拦截后动作</div>
          <div class="form-row">
            <div class="field">
              <label>审核服务故障策略</label>
              <select class="select" v-model="strategy.fail_mode">
                <option value="open">故障时放行（fail_open）</option>
                <option value="closed">故障时拦截（fail_closed）</option>
              </select>
            </div>
            <div class="field">
              <label>当前处置动作</label>
              <div class="flex gap6" style="flex-wrap: wrap; padding-top: 6px">
                <span class="tag" v-for="a in strategy.actions?.on_block || []" :key="a">{{ a }}</span>
                <span class="text3 fs12" v-if="!(strategy.actions?.on_block || []).length">默认（撤回+通知发送者）</span>
              </div>
            </div>
          </div>
        </div>
        <div class="card-body" v-else>
          <div class="empty"><b>{{ strategyLoading ? "加载中…" : "策略加载失败" }}</b></div>
        </div>
      </div>
    </div>
  </div>
</template>
