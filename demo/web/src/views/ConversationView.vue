<template>
  <div class="conv-page">
    <div class="conv-header">
      <el-input v-model="newPeer" placeholder="输入对方 UserID 发起会话，如 u_b" clearable @keyup.enter="startChat" />
      <el-button type="primary" @click="startChat">发起会话</el-button>
    </div>
    <div class="conv-list">
      <el-empty v-if="store.conversations.length === 0" description="暂无会话，输入 UserID 发起第一个会话吧" />
      <div
        v-for="conv in store.conversations"
        :key="conv.conv_id"
        class="conv-item"
        :class="{ active: conv.peer_id === activeChatPeer }"
        @click="openChat(conv)"
      >
        <div class="conv-avatar">{{ initialOf(store.displayName(conv.peer_id || "")) }}</div>
        <div class="conv-main">
          <div class="conv-name-row">
            <span class="conv-name">{{ store.displayName(conv.peer_id || "") }}</span>
            <span class="conv-time">{{ formatTime(conv.last_time || conv.updated_at) }}</span>
          </div>
          <div class="conv-preview-row">
            <span class="conv-preview">
              <el-icon v-if="conv.pinned" class="conv-icons"><Top /></el-icon>
              <el-icon v-if="conv.muted" class="conv-icons"><BellFilled /></el-icon>
              {{ msgPreview(conv) }}
            </span>
            <el-badge v-if="conv.unread > 0" :value="conv.unread" :max="99" />
            <el-dropdown v-else trigger="click" @command="(cmd: string) => onCommand(cmd, conv)">
              <el-icon class="conv-icons" @click.stop><MoreFilled /></el-icon>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item :command="'pin'">{{ conv.pinned ? "取消置顶" : "置顶" }}</el-dropdown-item>
                  <el-dropdown-item :command="'mute'">{{ conv.muted ? "取消免打扰" : "免打扰" }}</el-dropdown-item>
                  <el-dropdown-item :command="'delete'" divided>删除会话</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { BellFilled, MoreFilled, Top } from "@element-plus/icons-vue";
import { ConversationItem } from "@im/ts-core";
import { useIMStore } from "@/stores/im";
import { formatTime, initialOf, msgPreview } from "@/utils/format";

const store = useIMStore();
const router = useRouter();
const route = useRoute();

const newPeer = ref("");
const activeChatPeer = computed(() => (route.name === "chat" ? String(route.params.peer || "") : ""));

function startChat() {
  const peer = newPeer.value.trim();
  if (!peer) return;
  if (peer === store.userId) {
    ElMessage.warning("不能与自己会话");
    return;
  }
  newPeer.value = "";
  router.push(`/chat/${encodeURIComponent(peer)}`);
}

function openChat(conv: ConversationItem) {
  if (conv.peer_id) {
    router.push(`/chat/${encodeURIComponent(conv.peer_id)}`);
  }
}

async function onCommand(cmd: string, conv: ConversationItem) {
  try {
    if (cmd === "pin") await store.togglePin(conv);
    else if (cmd === "mute") await store.toggleMute(conv);
    else if (cmd === "delete") await store.removeConversation(conv);
  } catch (err) {
    ElMessage.error(`操作失败：${err instanceof Error ? err.message : String(err)}`);
  }
}
</script>
