<template>
  <div class="chat-page">
    <div class="chat-header">
      <div class="chat-title">{{ store.displayName(peer) }}</div>
      <div class="chat-actions">
        <el-button :icon="Phone" circle title="语音通话" @click="startCall('audio')" />
        <el-button :icon="VideoCamera" circle title="视频通话" @click="startCall('video')" />
      </div>
    </div>

    <div ref="msgListRef" class="chat-messages" @scroll="onScroll">
      <div v-if="!store.roamDone[peer]" class="chat-load-more">
        <el-button size="small" text type="primary" :loading="loadingRoam" @click="loadOlder">加载更多历史消息</el-button>
      </div>
      <div v-for="msg in list" :key="msg.msg_id" class="msg-row" :class="{ self: msg.from_id === store.userId }">
        <div class="msg-avatar" :class="{ peer: msg.from_id !== store.userId }">
          {{ initialOf(store.displayName(msg.from_id)) }}
        </div>
        <div class="msg-body">
          <div v-if="msg.status === 'revoked'" class="msg-bubble revoked">消息已撤回</div>
          <div v-else-if="msg.msg_type === MsgType.Image" class="msg-bubble image">
            <el-image :src="String(msg.content?.url || '')" :preview-src-list="[String(msg.content?.url || '')]" fit="cover" hide-on-click-modal preview-teleported />
          </div>
          <div v-else class="msg-bubble">{{ msgText(msg) }}</div>
          <div class="msg-meta">
            <span>{{ formatMsgTime(msg.created_at) }}</span>
            <span
              v-if="msg.from_id === store.userId && msg.status !== 'revoked'"
              class="msg-revoke-btn"
              @click="onRevoke(msg.msg_id)"
            >撤回</span>
            <span v-if="msg.from_id === store.userId && isLastSelf(msg)">{{ readLabel(msg) }}</span>
          </div>
        </div>
      </div>
    </div>

    <div class="chat-input">
      <div class="chat-input-toolbar">
        <el-button :icon="Picture" circle title="发送图片" @click="fileInput?.click()" />
        <input ref="fileInput" type="file" accept="image/*" style="display: none" @change="onPickImage" />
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
        <el-button type="primary" :disabled="!draft.trim()" :loading="sending" @click="onSend">发送</el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { Phone, Picture, VideoCamera } from "@element-plus/icons-vue";
import { C2CMessage, MsgType } from "@im/ts-core";
import { useIMStore } from "@/stores/im";
import { formatMsgTime, initialOf, msgText } from "@/utils/format";

const props = defineProps<{ peer: string }>();

const store = useIMStore();
const router = useRouter();

const draft = ref("");
const sending = ref(false);
const loadingRoam = ref(false);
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

async function onSend() {
  const text = draft.value.trim();
  if (!text) return;
  sending.value = true;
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

async function startCall(mediaType: "audio" | "video") {
  try {
    await store.startCall(props.peer, mediaType);
    router.push("/call");
  } catch (err) {
    ElMessage.error(`呼叫失败：${errMsg(err)}`);
  }
}
</script>
