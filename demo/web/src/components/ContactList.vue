<template>
  <div class="contact-list-root">
    <div class="contact-header">
      <div class="title">联系人</div>
      <button class="create-btn" type="button" title="添加好友" @click="addOpen = true">
        <el-icon :size="18"><Plus /></el-icon>
      </button>
    </div>

    <div class="contact-body">
      <!-- 新的好友申请 -->
      <div class="section">
        <div
          class="nav-item"
          :class="{ active: panel === 'applications' }"
          @click="onSelectApplications"
        >
          <div class="nav-icon apps"><el-icon><UserFilled /></el-icon></div>
          <span>新的好友</span>
          <span v-if="store.applications.length" class="count">{{ store.applications.length }}</span>
        </div>
      </div>

      <div class="section">
        <div class="section-label">好友 · {{ store.friends.length }}</div>
        <div v-if="store.friends.length === 0" class="empty-hint">暂无好友，点击右上角添加</div>
        <div
          v-for="f in store.friends"
          :key="f.peer_id"
          class="friend-item"
          :class="{ active: panel === 'friend' && selectedFriend === f.peer_id }"
          @click="selectFriend(f.peer_id)"
        >
          <Avatar :name="store.displayName(f.peer_id)" />
          <div class="friend-meta">
            <div class="friend-name">{{ store.displayName(f.peer_id) }}</div>
            <div class="friend-id">{{ f.peer_id }}</div>
          </div>
        </div>
      </div>
    </div>

    <el-dialog v-model="addOpen" title="添加好友" width="400px" align-center destroy-on-close>
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="UserID">
          <el-input v-model="addForm.toUserId" placeholder="如 u_b" clearable />
        </el-form-item>
        <el-form-item label="验证信息">
          <el-input v-model="addForm.message" placeholder="我是…" maxlength="64" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="addOpen = false">取消</el-button>
        <el-button type="primary" :loading="adding" @click="onAdd">发送申请</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { Plus, UserFilled } from "@element-plus/icons-vue";
import Avatar from "@/components/Avatar.vue";
import { useIMStore } from "@/stores/im";

defineProps<{
  panel: "none" | "applications" | "friend";
  selectedFriend: string;
}>();

const emit = defineEmits<{
  selectApplications: [];
  selectFriend: [peer: string];
}>();

const store = useIMStore();
const addOpen = ref(false);
const adding = ref(false);
const addForm = reactive({ toUserId: "", message: "" });

function onSelectApplications() {
  emit("selectApplications");
}

function selectFriend(peer: string) {
  emit("selectFriend", peer);
}

async function onAdd() {
  const to = addForm.toUserId.trim();
  if (!to) {
    ElMessage.warning("请输入对方 UserID");
    return;
  }
  adding.value = true;
  try {
    await store.addFriend(to, addForm.message.trim());
    ElMessage.success("好友申请已发送");
    addOpen.value = false;
    addForm.toUserId = "";
    addForm.message = "";
  } catch (err) {
    ElMessage.error(`申请失败：${err instanceof Error ? err.message : String(err)}`);
  } finally {
    adding.value = false;
  }
}
</script>

<style scoped>
.contact-list-root {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #fff;
}

.contact-header {
  height: 56px;
  padding: 0 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid var(--im-stroke);
}

.title {
  font-size: 16px;
  font-weight: 600;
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
}

.create-btn:hover {
  background: var(--im-primary-soft);
  color: var(--im-primary);
}

.contact-body {
  flex: 1;
  overflow-y: auto;
}

.section {
  padding: 8px 0;
}

.section-label {
  padding: 8px 16px 6px;
  font-size: 12px;
  color: var(--im-text-tertiary);
}

.nav-item,
.friend-item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;
  cursor: pointer;
}

.nav-item:hover,
.friend-item:hover {
  background: rgba(0, 0, 0, 0.03);
}

.nav-item.active,
.friend-item.active {
  background: var(--im-primary-soft);
}

.nav-icon {
  width: 40px;
  height: 40px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
  font-size: 18px;
}

.nav-icon.apps {
  background: #fa9d3b;
}

.count {
  margin-left: auto;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: 9px;
  background: var(--im-danger);
  color: #fff;
  font-size: 11px;
  line-height: 18px;
  text-align: center;
}

.friend-meta {
  min-width: 0;
}

.friend-name {
  font-size: 14px;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.friend-id {
  font-size: 12px;
  color: var(--im-text-tertiary);
  margin-top: 2px;
}

.empty-hint {
  padding: 12px 16px;
  font-size: 12px;
  color: var(--im-text-tertiary);
}
</style>
