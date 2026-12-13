<template>
  <div class="contact-info">
    <template v-if="mode === 'applications'">
      <div class="info-header">新的好友</div>
      <div class="info-body">
        <el-empty v-if="store.applications.length === 0" description="暂无好友申请" :image-size="72" />
        <div v-for="app in store.applications" :key="app.request_id" class="app-row">
          <Avatar :name="store.displayName(app.from_id)" size="lg" />
          <div class="app-meta">
            <div class="app-name">{{ store.displayName(app.from_id) }}</div>
            <div class="app-msg">{{ app.message || "请求加你为好友" }}</div>
            <div class="app-id">ID: {{ app.from_id }}</div>
          </div>
          <div class="app-actions">
            <el-button type="primary" @click="onRespond(app.request_id, 'accept')">同意</el-button>
            <el-button @click="onRespond(app.request_id, 'reject')">拒绝</el-button>
          </div>
        </div>
      </div>
    </template>

    <template v-else-if="mode === 'friend' && friendId">
      <div class="info-header">联系人资料</div>
      <div class="info-body profile">
        <Avatar :name="store.displayName(friendId)" size="lg" class="profile-avatar" />
        <div class="profile-name">{{ store.displayName(friendId) }}</div>
        <div class="profile-id">UserID：{{ friendId }}</div>
        <div class="profile-actions">
          <el-button type="primary" @click="emit('chat', friendId)">发消息</el-button>
          <el-button type="danger" plain @click="onRemove">删除好友</el-button>
        </div>
      </div>
    </template>

    <div v-else class="empty-chat">
      <div class="empty-chat-icon">👥</div>
      <div class="empty-chat-title">联系人</div>
      <div class="empty-chat-desc">选择好友查看资料，或处理好友申请</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ElMessage, ElMessageBox } from "element-plus";
import Avatar from "@/components/Avatar.vue";
import { useIMStore } from "@/stores/im";

const props = defineProps<{
  mode: "none" | "applications" | "friend";
  friendId: string;
}>();

const emit = defineEmits<{
  chat: [peer: string];
}>();

const store = useIMStore();

async function onRespond(requestId: string, action: "accept" | "reject") {
  try {
    await store.respondFriend(requestId, action);
    ElMessage.success(action === "accept" ? "已同意" : "已拒绝");
  } catch (err) {
    ElMessage.error(`操作失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

async function onRemove() {
  if (!props.friendId) return;
  try {
    await ElMessageBox.confirm(`确定删除好友 ${store.displayName(props.friendId)}？`, "删除好友", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消",
    });
    await store.removeFriend(props.friendId);
    ElMessage.success("已删除好友");
  } catch {
    // 取消或失败
  }
}
</script>

<style scoped>
.contact-info {
  flex: 1;
  display: flex;
  flex-direction: column;
  background: var(--im-bg-operate);
  min-width: 0;
}

.info-header {
  height: 56px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  font-size: 15px;
  font-weight: 600;
  background: #fff;
  border-bottom: 1px solid var(--im-stroke);
}

.info-body {
  flex: 1;
  overflow-y: auto;
  padding: 16px 20px;
}

.app-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px;
  background: #fff;
  border-radius: 10px;
  margin-bottom: 12px;
  border: 1px solid var(--im-stroke);
}

.app-meta {
  flex: 1;
  min-width: 0;
}

.app-name {
  font-size: 15px;
  font-weight: 600;
}

.app-msg {
  font-size: 13px;
  color: var(--im-text-secondary);
  margin-top: 4px;
}

.app-id {
  font-size: 12px;
  color: var(--im-text-tertiary);
  margin-top: 2px;
}

.app-actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}

.profile {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding-top: 48px;
}

.profile-avatar {
  margin-bottom: 16px;
}

.profile-name {
  font-size: 20px;
  font-weight: 600;
  margin-bottom: 6px;
}

.profile-id {
  font-size: 13px;
  color: var(--im-text-secondary);
  margin-bottom: 28px;
}

.profile-actions {
  display: flex;
  gap: 12px;
}
</style>
