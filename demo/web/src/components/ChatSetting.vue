<template>
  <div class="chat-setting">
    <div class="setting-header">
      <span>聊天设置</span>
      <button class="icon-btn" type="button" @click="emit('close')">
        <el-icon :size="18"><Close /></el-icon>
      </button>
    </div>
    <div class="setting-profile">
      <Avatar :name="store.displayName(peer)" size="lg" />
      <div class="setting-name">{{ store.displayName(peer) }}</div>
      <div class="setting-id">ID: {{ peer }}</div>
    </div>
    <div class="setting-list">
      <div class="setting-row">
        <span>消息免打扰</span>
        <el-switch :model-value="!!conv?.muted" @change="onMute" />
      </div>
      <div class="setting-row">
        <span>置顶聊天</span>
        <el-switch :model-value="!!conv?.pinned" @change="onPin" />
      </div>
      <button class="danger-btn" type="button" @click="onDelete">删除会话</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { Close } from "@element-plus/icons-vue";
import Avatar from "@/components/Avatar.vue";
import { useIMStore } from "@/stores/im";

const props = defineProps<{
  peer: string;
}>();

const emit = defineEmits<{
  close: [];
  deleted: [];
}>();

const store = useIMStore();
const conv = computed(() => store.conversations.find((c) => c.peer_id === props.peer));

async function onMute() {
  if (!conv.value) {
    ElMessage.info("会话尚未产生消息，暂无法设置");
    return;
  }
  try {
    await store.toggleMute(conv.value);
  } catch (err) {
    ElMessage.error(`操作失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

async function onPin() {
  if (!conv.value) {
    ElMessage.info("会话尚未产生消息，暂无法设置");
    return;
  }
  try {
    await store.togglePin(conv.value);
  } catch (err) {
    ElMessage.error(`操作失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

async function onDelete() {
  if (!conv.value) {
    emit("deleted");
    return;
  }
  try {
    await ElMessageBox.confirm("删除后聊天记录仍保留，仅从会话列表移除", "删除会话", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消",
    });
    await store.removeConversation(conv.value);
    emit("deleted");
  } catch {
    // 取消
  }
}
</script>

<style scoped>
.chat-setting {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #fff;
}

.setting-header {
  height: 56px;
  padding: 0 12px 0 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 15px;
  font-weight: 600;
  border-bottom: 1px solid var(--im-stroke);
}

.setting-profile {
  padding: 28px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  border-bottom: 1px solid var(--im-stroke);
}

.setting-name {
  margin-top: 12px;
  font-size: 16px;
  font-weight: 600;
}

.setting-id {
  margin-top: 4px;
  font-size: 12px;
  color: var(--im-text-tertiary);
}

.setting-list {
  padding: 8px 0;
}

.setting-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 20px;
  font-size: 14px;
}

.danger-btn {
  margin: 20px 20px 0;
  width: calc(100% - 40px);
  height: 40px;
  border: 1px solid var(--im-stroke);
  border-radius: 8px;
  background: #fff;
  color: var(--im-danger);
  font-size: 14px;
  cursor: pointer;
}

.danger-btn:hover {
  background: #fff5f5;
}
</style>
