<template>
  <div class="call-page">
    <div class="call-avatar">{{ initialOf(store.displayName(store.call.peer)) }}</div>
    <div class="call-name">{{ store.displayName(store.call.peer) }}</div>

    <template v-if="store.call.phase === 'outgoing'">
      <div class="call-status">正在等待对方接听（{{ store.call.mediaType === "audio" ? "语音" : "视频" }}通话）…</div>
    </template>
    <template v-else-if="store.call.phase === 'in_call'">
      <div class="call-timer">{{ durationText }}</div>
      <div class="call-status">通话中（{{ store.call.mediaType === "audio" ? "语音" : "视频" }}）</div>
    </template>
    <template v-else>
      <div class="call-status">通话已结束</div>
    </template>

    <div class="call-media-area">
      信令演示环境：当前媒体房 Token 为服务端 mock（room_id: {{ store.call.roomId || "—" }}）。
      接入真实 RTC 后，此处渲染本地 / 远端音视频画面，并用该 Token 进房。
    </div>

    <div class="call-buttons">
      <div v-if="store.call.phase === 'outgoing'" class="call-btn-wrap">
        <button class="call-btn cancel" @click="onCancel">
          <el-icon><Close /></el-icon>
        </button>
        <div class="call-btn-label">取消</div>
      </div>
      <div v-if="store.call.phase === 'in_call'" class="call-btn-wrap">
        <button class="call-btn hangup" @click="onHangup">
          <el-icon><Phone /></el-icon>
        </button>
        <div class="call-btn-label">挂断</div>
      </div>
      <div v-if="store.call.phase === 'idle'" class="call-btn-wrap">
        <el-button type="primary" @click="goBack">返回</el-button>
      </div>
    </div>

    <div class="call-token">call_id: {{ store.call.callId || "—" }} · token: {{ store.call.token || "—" }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { useRouter } from "vue-router";
import { Close, Phone } from "@element-plus/icons-vue";
import { useIMStore } from "@/stores/im";
import { formatDuration, initialOf } from "@/utils/format";

const store = useIMStore();
const router = useRouter();

// 通话计时：每秒刷新一次。
const now = ref(Date.now());
const timer = setInterval(() => {
  now.value = Date.now();
}, 1000);
onBeforeUnmount(() => clearInterval(timer));

const durationText = computed(() => formatDuration(now.value - (store.call.startedAt || now.value)));

async function onCancel() {
  await store.cancelCall();
  goBack();
}

async function onHangup() {
  await store.hangupCall();
  goBack();
}

function goBack() {
  router.back();
}
</script>
