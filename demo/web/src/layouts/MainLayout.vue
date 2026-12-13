<template>
  <div class="chat-layout">
    <SideTab :active-tab="activeTab" @tab-change="onTabChange" @logout="onLogout" />

    <div class="list-panel">
      <ConversationList
        v-show="activeTab === 'conversations'"
        :active-peer="activePeer"
        @select="onSelectConv"
        @create="onCreateChat"
      />
      <ContactList
        v-show="activeTab === 'contacts'"
        :panel="contactPanel"
        :selected-friend="selectedFriend"
        @select-applications="onSelectApplications"
        @select-friend="onSelectFriend"
      />
    </div>

    <div class="chat-panel">
      <!-- 通话全屏 -->
      <CallView v-if="route.name === 'call'" />

      <!-- 联系人详情 -->
      <ContactInfo
        v-else-if="activeTab === 'contacts'"
        :mode="contactPanel"
        :friend-id="selectedFriend"
        @chat="onCreateChat"
      />

      <!-- 聊天 + 设置侧栏 -->
      <template v-else-if="activePeer">
        <div class="detail-panel">
          <ChatView :peer="activePeer" :key="activePeer" @toggle-setting="settingOpen = !settingOpen" />
        </div>
        <aside v-if="settingOpen" class="float-sidebar">
          <ChatSetting :peer="activePeer" @close="settingOpen = false" @deleted="onConvDeleted" />
        </aside>
      </template>

      <!-- 空态 -->
      <div v-else class="empty-chat">
        <div class="empty-chat-icon">💬</div>
        <div class="empty-chat-title">暂无会话</div>
        <div class="empty-chat-desc">选择一个会话开始聊天</div>
      </div>
    </div>

    <!-- 全局来电浮层 -->
    <div v-if="incomingVisible" class="incoming-overlay">
      <div class="incoming-card">
        <div class="call-avatar">{{ initialOf(store.displayName(store.call.peer)) }}</div>
        <div class="call-name">{{ store.displayName(store.call.peer) }}</div>
        <div class="call-status">邀请你进行{{ store.call.mediaType === "audio" ? "语音" : "视频" }}通话…</div>
        <div class="incoming-actions">
          <div class="call-btn-wrap">
            <button class="call-btn reject" type="button" @click="onReject">
              <el-icon><Close /></el-icon>
            </button>
            <div class="call-btn-label">拒绝</div>
          </div>
          <div class="call-btn-wrap">
            <button class="call-btn accept" type="button" @click="onAccept">
              <el-icon><Phone /></el-icon>
            </button>
            <div class="call-btn-label">接听</div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { Close, Phone } from "@element-plus/icons-vue";
import { ConversationItem } from "@im/ts-core";
import SideTab from "@/components/SideTab.vue";
import ConversationList from "@/components/ConversationList.vue";
import ContactList from "@/components/ContactList.vue";
import ContactInfo from "@/components/ContactInfo.vue";
import ChatSetting from "@/components/ChatSetting.vue";
import ChatView from "@/views/ChatView.vue";
import CallView from "@/views/CallView.vue";
import { useIMStore } from "@/stores/im";
import { initialOf } from "@/utils/format";

const store = useIMStore();
const route = useRoute();
const router = useRouter();

const settingOpen = ref(false);
const contactPanel = ref<"none" | "applications" | "friend">("none");
const selectedFriend = ref("");

const activeTab = computed<"conversations" | "contacts">(() =>
  route.path.startsWith("/contacts") ? "contacts" : "conversations"
);

const activePeer = computed(() => {
  if (route.name === "chat") return String(route.params.peer || "");
  return "";
});

watch(
  () => activePeer.value,
  () => {
    settingOpen.value = false;
  }
);

watch(
  () => activeTab.value,
  () => {
    settingOpen.value = false;
  }
);

const incomingVisible = ref(false);
watch(
  () => store.call.phase,
  (phase, prev) => {
    incomingVisible.value = phase === "incoming";
    if (phase === "in_call" && prev === "outgoing" && route.name !== "call") {
      router.push("/call");
    }
    if (phase === "idle" && store.call.reason) {
      ElMessage.info(store.call.reason);
      if (route.name === "call") {
        const peer = store.call.peer;
        router.replace(peer ? `/chat/${encodeURIComponent(peer)}` : "/conversations");
      }
      store.call.reason = "";
    }
  }
);

watch(
  () => store.loggedIn,
  (v) => {
    if (!v) {
      ElMessage.warning("连接已断开或账号在他端登录");
      router.replace("/login");
    }
  }
);

function onTabChange(tab: "conversations" | "contacts") {
  if (tab === "contacts") {
    router.push("/contacts");
  } else if (activePeer.value) {
    router.push(`/chat/${encodeURIComponent(activePeer.value)}`);
  } else {
    router.push("/conversations");
  }
}

function onSelectConv(conv: ConversationItem) {
  if (conv.peer_id) {
    router.push(`/chat/${encodeURIComponent(conv.peer_id)}`);
  }
}

function onCreateChat(peer: string) {
  if (!peer) {
    router.push("/conversations");
    return;
  }
  router.push(`/chat/${encodeURIComponent(peer)}`);
}

function onSelectApplications() {
  contactPanel.value = "applications";
  selectedFriend.value = "";
}

function onSelectFriend(peer: string) {
  contactPanel.value = "friend";
  selectedFriend.value = peer;
}

function onConvDeleted() {
  settingOpen.value = false;
  router.push("/conversations");
}

async function onAccept() {
  try {
    await store.acceptCall();
    router.push("/call");
  } catch (err) {
    ElMessage.error(`接听失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

async function onReject() {
  await store.rejectCall();
}

async function onLogout() {
  await store.logout();
  router.replace("/login");
}
</script>
