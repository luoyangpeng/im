<template>
  <div class="chat-page">
    <div class="chat-header">
      <div class="chat-title">{{ store.displayName(peer) }}</div>
      <div class="chat-actions">
        <button class="icon-btn" type="button" title="语音通话" @click="startCall('audio')">
          <el-icon :size="20"><Phone /></el-icon>
        </button>
        <button class="icon-btn" type="button" title="视频通话" @click="startCall('video')">
          <el-icon :size="20"><VideoCamera /></el-icon>
        </button>
        <button class="icon-btn" type="button" title="设置" @click="emit('toggleSetting')">
          <el-icon :size="20"><MoreFilled /></el-icon>
        </button>
      </div>
    </div>

    <div ref="msgListRef" class="chat-messages" @scroll="onScroll">
      <div v-if="!store.roamDone[peer]" class="chat-load-more">
        <el-button size="small" text type="primary" :loading="loadingRoam" @click="loadOlder">
          加载更多历史消息
        </el-button>
      </div>
      <div v-else-if="list.length" class="chat-load-more done">—— 已加载全部 ——</div>

      <template v-for="(msg, idx) in list" :key="msg.msg_id">
        <div v-if="showTimeDivider(idx)" class="time-divider">
          <span>{{ formatTimeDivider(msg.created_at) }}</span>
        </div>
        <div class="msg-row" :class="{ self: msg.from_id === store.userId }">
          <Avatar :name="store.displayName(msg.from_id)" size="sm" />
          <div class="msg-body">
            <div v-if="msg.status === 'revoked'" class="msg-bubble revoked">消息已撤回</div>
            <div v-else-if="msg.msg_type === MsgType.Image" class="msg-bubble image">
              <el-image
                :src="String(msg.content?.url || '')"
                :preview-src-list="[String(msg.content?.url || '')]"
                fit="cover"
                hide-on-click-modal
                preview-teleported
              />
            </div>
            <div v-else class="msg-bubble">{{ msgText(msg) }}</div>
            <div class="msg-meta">
              <span
                v-if="msg.from_id === store.userId && msg.status !== 'revoked'"
                class="msg-revoke-btn"
                @click="onRevoke(msg.msg_id)"
              >撤回</span>
              <span v-if="msg.from_id === store.userId && isLastSelf(msg)" class="read-state">
                {{ readLabel(msg) }}
              </span>
            </div>
          </div>
        </div>
      </template>
    </div>

    <div class="chat-input">
      <div class="chat-input-toolbar">
        <div class="toolbar-left">
          <button class="icon-btn" type="button" title="表情" @click="emojiOpen = !emojiOpen">
            <el-icon :size="22"><Orange /></el-icon>
          </button>
          <button class="icon-btn" type="button" title="图片" @click="fileInput?.click()">
            <el-icon :size="22"><Picture /></el-icon>
          </button>
          <button class="icon-btn" type="button" title="语音通话" @click="startCall('audio')">
            <el-icon :size="22"><Phone /></el-icon>
          </button>
          <button class="icon-btn" type="button" title="视频通话" @click="startCall('video')">
            <el-icon :size="22"><VideoCamera /></el-icon>
          </button>
          <input ref="fileInput" type="file" accept="image/*" hidden @change="onPickImage" />
        </div>
      </div>

      <div v-if="emojiOpen" class="emoji-panel">
        <button
          v-for="e in EMOJIS"
          :key="e"
          type="button"
          class="emoji-item"
          @click="insertEmoji(e)"
        >{{ e }}</button>
      </div>

      <el-input
        v-model="draft"
        type="textarea"
        :rows="3"
        resize="none"
        placeholder="输入消息，Enter 发送，Shift+Enter 换行"
        @keydown.enter.exact.prevent="onSend"
      />
      <div class="chat-input-footer">
        <span class="hint">Enter 发送</span>
        <el-button type="primary" :disabled="!draft.trim()" :loading="sending" @click="onSend">
          发送
        </el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { MoreFilled, Orange, Phone, Picture, VideoCamera } from "@element-plus/icons-vue";
import { C2CMessage, MsgType } from "@im/ts-core";
import Avatar from "@/components/Avatar.vue";
import { useIMStore } from "@/stores/im";
import { formatMsgTime, formatTime, msgText } from "@/utils/format";

const EMOJIS = [
  "😀", "😁", "😂", "🤣", "😃", "😄", "😅", "😆", "😉", "😊",
  "😋", "😎", "😍", "😘", "🥰", "😗", "🙂", "🤗", "🤩", "🤔",
  "🤨", "😐", "😑", "😶", "🙄", "😏", "😣", "😥", "😮", "🤐",
  "😯", "😪", "😫", "🥱", "😴", "😌", "😛", "😜", "😝", "🤤",
  "😒", "😓", "😔", "😕", "🙃", "🤑", "😲", "☹️", "🙁", "😖",
  "😞", "😟", "😤", "😢", "😭", "😦", "😧", "😨", "😩", "🤯",
  "😬", "😰", "😱", "🥵", "🥶", "😳", "🤪", "😵", "😡", "😠",
  "🤬", "😷", "🤒", "🤕", "🤢", "🤮", "🥴", "😇", "🥳", "🥺",
  "🤠", "🤡", "🤥", "🤫", "🤭", "🧐", "🤓", "😈", "👿", "👍",
  "👎", "👏", "🙏", "💪", "❤️", "💔", "🔥", "⭐", "🎉", "💯",
];

const props = defineProps<{ peer: string }>();
const emit = defineEmits<{ toggleSetting: [] }>();

const store = useIMStore();
const router = useRouter();

const draft = ref("");
const sending = ref(false);
const loadingRoam = ref(false);
const emojiOpen = ref(false);
const msgListRef = ref<HTMLElement | null>(null);
const fileInput = ref<HTMLInputElement | null>(null);

const list = computed(() => store.messages[props.peer] || []);

onMounted(async () => {
  store.activePeer = props.peer;
  await store.ensureProfiles([props.peer]);
  if (!list.value.length) {
    loadingRoam.value = true;
    await store.loadRoam(props.peer).catch((err) => ElMessage.error(`拉取漫游失败：${errMsg(err)}`));
    loadingRoam.value = false;
  }
  await store.markRead(props.peer);
  scrollToBottom();
});

onBeforeUnmount(() => {
  store.activePeer = "";
});

watch(
  () => props.peer,
  async (peer) => {
    emojiOpen.value = false;
    store.activePeer = peer;
    await store.ensureProfiles([peer]);
    if (!(store.messages[peer] || []).length) {
      loadingRoam.value = true;
      await store.loadRoam(peer).catch((err) => ElMessage.error(`拉取漫游失败：${errMsg(err)}`));
      loadingRoam.value = false;
    }
    await store.markRead(peer);
    await nextTick();
    scrollToBottom();
  }
);

watch(
  () => list.value.length,
  async () => {
    await nextTick();
    scrollToBottom();
  }
);

function errMsg(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function scrollToBottom() {
  const el = msgListRef.value;
  if (el) el.scrollTop = el.scrollHeight;
}

async function loadOlder() {
  const first = list.value[0];
  loadingRoam.value = true;
  try {
    await store.loadRoam(props.peer, first ? first.msg_seq : 0);
  } catch (err) {
    ElMessage.error(`加载失败：${errMsg(err)}`);
  } finally {
    loadingRoam.value = false;
  }
}

function onScroll() {
  const el = msgListRef.value;
  if (el && el.scrollTop === 0 && !store.roamDone[props.peer] && !loadingRoam.value) {
    void loadOlder();
  }
}

function insertEmoji(e: string) {
  draft.value += e;
}

async function onSend() {
  const text = draft.value.trim();
  if (!text) return;
  sending.value = true;
  emojiOpen.value = false;
  try {
    await store.sendText(props.peer, text);
    draft.value = "";
  } catch (err) {
    ElMessage.error(`发送失败：${errMsg(err)}`);
  } finally {
    sending.value = false;
  }
}

async function onPickImage(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  try {
    await store.sendImage(props.peer, file);
  } catch (err) {
    ElMessage.error(`图片发送失败：${errMsg(err)}`);
  }
}

async function onRevoke(msgId: string) {
  try {
    await store.revoke(msgId);
  } catch (err) {
    ElMessage.error(`撤回失败：${errMsg(err)}`);
  }
}

function isLastSelf(msg: C2CMessage): boolean {
  const selfMsgs = list.value.filter((m) => m.from_id === store.userId && m.status !== "revoked");
  return selfMsgs.length > 0 && selfMsgs[selfMsgs.length - 1].msg_id === msg.msg_id;
}

function readLabel(msg: C2CMessage): string {
  return msg.msg_seq <= (store.peerReadSeq[props.peer] || 0) ? "已读" : "未读";
}

function showTimeDivider(idx: number): boolean {
  if (idx === 0) return true;
  const prev = list.value[idx - 1];
  const cur = list.value[idx];
  if (!prev?.created_at || !cur?.created_at) return false;
  return Math.abs(new Date(cur.created_at).getTime() - new Date(prev.created_at).getTime()) > 5 * 60 * 1000;
}

function formatTimeDivider(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const datePart = formatTime(iso);
  if (datePart.includes(":")) return datePart;
  return `${datePart} ${formatMsgTime(iso)}`;
}

async function startCall(mediaType: "audio" | "video") {
  try {
    await store.startCall(props.peer, mediaType);
    router.push("/call");
  } catch (err) {
    ElMessage.error(`呼叫失败：${errMsg(err)}`);
  }
}
</script>

<style scoped>
.chat-page {
  flex: 1;
  min-width: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--im-bg-chat);
}

.chat-header {
  height: 56px;
  background: #fff;
  padding: 0 16px;
  border-bottom: 1px solid var(--im-stroke);
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-shrink: 0;
}

.chat-title {
  font-size: 15px;
  font-weight: 600;
}

.chat-actions {
  display: flex;
  gap: 4px;
}

.chat-messages {
  flex: 1;
  overflow-y: auto;
  padding: 16px 20px;
}

.chat-load-more {
  text-align: center;
  margin-bottom: 12px;
}

.chat-load-more.done {
  font-size: 12px;
  color: var(--im-text-tertiary);
}

.time-divider {
  display: flex;
  justify-content: center;
  margin: 12px 0;
}

.time-divider span {
  font-size: 12px;
  color: var(--im-text-tertiary);
  background: rgba(0, 0, 0, 0.04);
  padding: 2px 10px;
  border-radius: 10px;
}

.msg-row {
  display: flex;
  margin-bottom: 14px;
  align-items: flex-start;
  gap: 10px;
}

.msg-row.self {
  flex-direction: row-reverse;
}

.msg-body {
  max-width: 58%;
}

.msg-bubble {
  background: var(--im-bg-bubble-peer);
  border-radius: 6px;
  padding: 9px 12px;
  font-size: 14px;
  line-height: 1.55;
  word-break: break-word;
  white-space: pre-wrap;
  box-shadow: 0 1px 1px rgba(0, 0, 0, 0.04);
}

.msg-row.self .msg-bubble {
  background: var(--im-bg-bubble-self);
}

.msg-bubble.image {
  padding: 4px;
  background: #fff;
}

.msg-bubble.image :deep(.el-image) {
  max-width: 240px;
  max-height: 240px;
  border-radius: 4px;
  display: block;
}

.msg-bubble.revoked {
  color: var(--im-text-tertiary);
  font-style: italic;
  background: rgba(0, 0, 0, 0.04);
  box-shadow: none;
}

.msg-meta {
  font-size: 11px;
  color: var(--im-text-tertiary);
  margin-top: 4px;
  display: flex;
  gap: 8px;
  align-items: center;
  min-height: 16px;
}

.msg-row.self .msg-meta {
  justify-content: flex-end;
}

.msg-revoke-btn {
  color: var(--im-primary);
  cursor: pointer;
  visibility: hidden;
}

.msg-row:hover .msg-revoke-btn {
  visibility: visible;
}

.read-state {
  color: var(--im-text-tertiary);
}

.chat-input {
  background: #fff;
  border-top: 1px solid var(--im-stroke);
  padding: 6px 12px 10px;
  flex-shrink: 0;
  position: relative;
}

.chat-input-toolbar {
  display: flex;
  justify-content: space-between;
  margin-bottom: 4px;
}

.toolbar-left {
  display: flex;
  gap: 2px;
}

.emoji-panel {
  position: absolute;
  left: 12px;
  right: 12px;
  bottom: 100%;
  margin-bottom: 4px;
  max-height: 180px;
  overflow-y: auto;
  background: #fff;
  border: 1px solid var(--im-stroke);
  border-radius: 10px;
  box-shadow: 0 -4px 20px rgba(0, 0, 0, 0.08);
  padding: 10px;
  display: grid;
  grid-template-columns: repeat(10, 1fr);
  gap: 4px;
  z-index: 10;
}

.emoji-item {
  border: none;
  background: transparent;
  font-size: 22px;
  line-height: 1.4;
  cursor: pointer;
  border-radius: 6px;
  padding: 2px;
}

.emoji-item:hover {
  background: var(--im-bg-function);
}

.chat-input :deep(.el-textarea__inner) {
  box-shadow: none;
  background: transparent;
  padding: 4px 4px 8px;
  font-size: 14px;
}

.chat-input-footer {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 12px;
}

.chat-input-footer .hint {
  font-size: 12px;
  color: var(--im-text-tertiary);
}
</style>
