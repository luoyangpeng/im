<template>
  <aside class="side-tab">
    <div class="avatar-wrapper" @click.stop="showUserTip = !showUserTip">
      <Avatar :name="store.userId" size="lg" />
      <div v-if="showUserTip" class="tooltip" @click.stop>
        <div class="tooltip-name">{{ store.displayName(store.userId) }}</div>
        <div class="tooltip-id">ID: {{ store.userId }}</div>
        <button class="logout-btn" type="button" @click.stop="emit('logout')">退出登录</button>
      </div>
    </div>

    <div class="tabs">
      <div
        class="tab-item"
        :class="{ active: activeTab === 'conversations' }"
        title="会话"
        @click="emit('tabChange', 'conversations')"
      >
        <el-icon :size="24"><ChatDotRound /></el-icon>
        <span v-if="store.unreadTotal > 0" class="badge-dot">{{ store.unreadTotal > 99 ? "99+" : store.unreadTotal }}</span>
      </div>
      <div
        class="tab-item"
        :class="{ active: activeTab === 'contacts' }"
        title="联系人"
        @click="emit('tabChange', 'contacts')"
      >
        <el-icon :size="24"><User /></el-icon>
        <span v-if="store.applications.length > 0" class="badge-dot">{{ store.applications.length }}</span>
      </div>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref } from "vue";
import { ChatDotRound, User } from "@element-plus/icons-vue";
import Avatar from "@/components/Avatar.vue";
import { useIMStore } from "@/stores/im";

defineProps<{
  activeTab: "conversations" | "contacts";
}>();

const emit = defineEmits<{
  tabChange: [tab: "conversations" | "contacts"];
  logout: [];
}>();

const store = useIMStore();
const showUserTip = ref(false);

function onDocClick() {
  showUserTip.value = false;
}

onMounted(() => document.addEventListener("click", onDocClick));
onBeforeUnmount(() => document.removeEventListener("click", onDocClick));
</script>

<style scoped>
.side-tab {
  width: var(--im-side-width);
  height: 100%;
  background: var(--im-bg-function);
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 20px 0;
  flex-shrink: 0;
  border-right: 1px solid var(--im-stroke);
}

.avatar-wrapper {
  position: relative;
  margin-bottom: 24px;
  cursor: pointer;
}

.avatar-wrapper:hover :deep(.im-avatar) {
  transform: scale(1.05);
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.15);
}

.tooltip {
  position: absolute;
  left: 68px;
  top: 50%;
  transform: translateY(-50%);
  padding: 12px 14px;
  background: rgba(0, 0, 0, 0.88);
  color: #fff;
  border-radius: 8px;
  white-space: nowrap;
  z-index: 1000;
  min-width: 140px;
}

.tooltip::before {
  content: "";
  position: absolute;
  left: -6px;
  top: 50%;
  transform: translateY(-50%);
  border: 6px solid transparent;
  border-right-color: rgba(0, 0, 0, 0.88);
}

.tooltip-name {
  font-size: 14px;
  font-weight: 500;
  margin-bottom: 4px;
}

.tooltip-id {
  font-size: 12px;
  opacity: 0.8;
  margin-bottom: 10px;
}

.logout-btn {
  width: 100%;
  border: none;
  border-radius: 4px;
  padding: 6px 0;
  background: rgba(255, 255, 255, 0.12);
  color: #fff;
  cursor: pointer;
  font-size: 12px;
}

.logout-btn:hover {
  background: rgba(255, 255, 255, 0.2);
}

.tabs {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.tab-item {
  position: relative;
  width: 48px;
  height: 48px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 12px;
  cursor: pointer;
  transition: all 0.2s;
  color: var(--im-text-primary);
}

.tab-item:hover {
  background: rgba(0, 0, 0, 0.05);
}

.tab-item.active {
  background: var(--im-primary);
  color: var(--im-text-button);
}
</style>
