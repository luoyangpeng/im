<template>
  <div class="conv-list-root">
    <div class="conv-header">
      <div class="search-row">
        <el-input
          v-model="keyword"
          class="search-input"
          placeholder="搜索会话"
          clearable
          :prefix-icon="Search"
        />
        <button class="create-btn" type="button" title="发起会话" @click="createOpen = true">
          <el-icon :size="18"><Plus /></el-icon>
        </button>
      </div>
    </div>

    <div class="conv-list">
      <div v-if="filtered.length === 0" class="conv-empty">
        <p>暂无会话</p>
        <p class="hint">点击右上角 + 发起第一个会话</p>
      </div>
      <div
        v-for="conv in filtered"
        :key="conv.conv_id"
        class="conv-item"
        :class="{ active: conv.peer_id === activePeer, pinned: conv.pinned }"
        @click="emit('select', conv)"
        @contextmenu.prevent="openMenu($event, conv)"
      >
        <Avatar :name="store.displayName(conv.peer_id || '')" />
        <div class="conv-main">
          <div class="conv-name-row">
            <span class="conv-name">{{ store.displayName(conv.peer_id || "") }}</span>
            <span class="conv-time">{{ formatTime(conv.last_time || conv.updated_at) }}</span>
          </div>
          <div class="conv-preview-row">
            <span class="conv-preview">
              <el-icon v-if="conv.muted" class="mute-icon"><BellFilled /></el-icon>
              {{ msgPreview(conv) }}
            </span>
            <span v-if="conv.unread > 0" class="unread" :class="{ muted: conv.muted }">
              {{ conv.unread > 99 ? "99+" : conv.unread }}
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- 右键操作菜单 -->
    <teleport to="body">
      <div v-if="menu.visible" class="ctx-mask" @click="menu.visible = false" @contextmenu.prevent="menu.visible = false">
        <div class="ctx-menu" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" @click.stop>
          <button type="button" @click="runCmd('pin')">{{ menu.conv?.pinned ? "取消置顶" : "置顶" }}</button>
          <button type="button" @click="runCmd('mute')">{{ menu.conv?.muted ? "取消免打扰" : "消息免打扰" }}</button>
          <button type="button" class="danger" @click="runCmd('delete')">删除会话</button>
        </div>
      </div>
    </teleport>

    <!-- 创建会话弹层 -->
    <el-dialog v-model="createOpen" title="发起会话" width="400px" align-center destroy-on-close>
      <el-input
        v-model="newPeer"
        placeholder="输入对方 UserID，如 u_b"
        clearable
        autofocus
        @keyup.enter="confirmCreate"
      />
      <div class="friend-quick" v-if="store.friends.length">
        <div class="friend-quick-title">从好友中选择</div>
        <div
          v-for="f in store.friends"
          :key="f.peer_id"
          class="friend-quick-item"
          @click="pickFriend(f.peer_id)"
        >
          <Avatar :name="store.displayName(f.peer_id)" size="sm" />
          <span>{{ store.displayName(f.peer_id) }}</span>
        </div>
      </div>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" @click="confirmCreate">开始聊天</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { BellFilled, Plus, Search } from "@element-plus/icons-vue";
import { ConversationItem } from "@im/ts-core";
import Avatar from "@/components/Avatar.vue";
import { useIMStore } from "@/stores/im";
import { formatTime, msgPreview } from "@/utils/format";

const props = defineProps<{
  activePeer: string;
}>();

const emit = defineEmits<{
  select: [conv: ConversationItem];
  create: [peer: string];
}>();

const store = useIMStore();
const keyword = ref("");
const createOpen = ref(false);
const newPeer = ref("");
const menu = reactive<{ visible: boolean; x: number; y: number; conv: ConversationItem | null }>({
  visible: false,
  x: 0,
  y: 0,
  conv: null,
});

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  if (!kw) return store.conversations;
  return store.conversations.filter((c) => {
    const peer = c.peer_id || "";
    const name = store.displayName(peer).toLowerCase();
    return peer.toLowerCase().includes(kw) || name.includes(kw);
  });
});

function openMenu(ev: MouseEvent, conv: ConversationItem) {
  menu.visible = true;
  menu.x = Math.min(ev.clientX, window.innerWidth - 160);
  menu.y = Math.min(ev.clientY, window.innerHeight - 120);
  menu.conv = conv;
}

async function runCmd(cmd: string) {
  const conv = menu.conv;
  menu.visible = false;
  if (!conv) return;
  try {
    if (cmd === "pin") await store.togglePin(conv);
    else if (cmd === "mute") await store.toggleMute(conv);
    else if (cmd === "delete") {
      await store.removeConversation(conv);
      if (conv.peer_id === props.activePeer) emit("create", "");
    }
  } catch (err) {
    ElMessage.error(`操作失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

function confirmCreate() {
  const peer = newPeer.value.trim();
  if (!peer) return;
  if (peer === store.userId) {
    ElMessage.warning("不能与自己会话");
    return;
  }
  createOpen.value = false;
  newPeer.value = "";
  emit("create", peer);
}

function pickFriend(peer: string) {
  createOpen.value = false;
  newPeer.value = "";
  emit("create", peer);
}
</script>

<style scoped>
.conv-list-root {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #fff;
}

.conv-header {
  padding: 12px 12px 8px;
  border-bottom: 1px solid var(--im-stroke);
}

.search-row {
  display: flex;
  gap: 8px;
  align-items: center;
}

.search-input {
  flex: 1;
}

.search-input :deep(.el-input__wrapper) {
  border-radius: 6px;
  background: var(--im-bg-function);
  box-shadow: none;
}

.create-btn {
  width: 32px;
  height: 32px;
  border: none;
  border-radius: 6px;
  background: var(--im-bg-function);
  color: var(--im-text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
}

.create-btn:hover {
  background: var(--im-primary-soft);
  color: var(--im-primary);
}

.conv-list {
  flex: 1;
  overflow-y: auto;
}

.conv-empty {
  padding: 48px 20px;
  text-align: center;
  color: var(--im-text-tertiary);
  font-size: 14px;
}

.conv-empty .hint {
  font-size: 12px;
  margin-top: 6px;
}

.conv-item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  cursor: pointer;
  transition: background 0.15s;
}

.conv-item:hover {
  background: rgba(0, 0, 0, 0.03);
}

.conv-item.active {
  background: var(--im-primary-soft);
}

.conv-item.pinned {
  background: #fafafa;
}

.conv-item.pinned.active {
  background: var(--im-primary-soft);
}

.conv-main {
  flex: 1;
  min-width: 0;
}

.conv-name-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
}

.conv-name {
  font-size: 14px;
  color: var(--im-text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.conv-time {
  font-size: 11px;
  color: var(--im-text-tertiary);
  flex-shrink: 0;
}

.conv-preview-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 4px;
  gap: 8px;
}

.conv-preview {
  font-size: 12px;
  color: var(--im-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  display: flex;
  align-items: center;
  gap: 2px;
}

.mute-icon {
  font-size: 12px;
  color: var(--im-text-tertiary);
}

.unread {
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 9px;
  background: var(--im-danger);
  color: #fff;
  font-size: 11px;
  line-height: 18px;
  text-align: center;
  flex-shrink: 0;
}

.unread.muted {
  background: #c0c4cc;
}

.ctx-mask {
  position: fixed;
  inset: 0;
  z-index: 3000;
}

.ctx-menu {
  position: fixed;
  min-width: 140px;
  background: #fff;
  border-radius: 8px;
  box-shadow: 0 6px 24px rgba(0, 0, 0, 0.12);
  padding: 6px 0;
  overflow: hidden;
}

.ctx-menu button {
  display: block;
  width: 100%;
  border: none;
  background: transparent;
  text-align: left;
  padding: 10px 16px;
  font-size: 13px;
  cursor: pointer;
  color: var(--im-text-primary);
}

.ctx-menu button:hover {
  background: var(--im-bg-function);
}

.ctx-menu button.danger {
  color: var(--im-danger);
}

.friend-quick {
  margin-top: 16px;
  max-height: 220px;
  overflow-y: auto;
}

.friend-quick-title {
  font-size: 12px;
  color: var(--im-text-tertiary);
  margin-bottom: 8px;
}

.friend-quick-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px;
  border-radius: 6px;
  cursor: pointer;
  font-size: 13px;
}

.friend-quick-item:hover {
  background: var(--im-bg-function);
}
</style>
