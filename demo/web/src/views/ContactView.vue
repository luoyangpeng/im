<template>
  <div class="contact-page">
    <el-card class="contact-card" shadow="never">
      <div class="contact-card-title">添加好友</div>
      <el-form inline @submit.prevent>
        <el-form-item label="UserID">
          <el-input v-model="addForm.toUserId" placeholder="如 u_b" style="width: 180px" />
        </el-form-item>
        <el-form-item label="验证信息">
          <el-input v-model="addForm.message" placeholder="我是 …" style="width: 240px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="adding" @click="onAdd">发送申请</el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <el-card v-if="store.applications.length > 0" class="contact-card" shadow="never">
      <div class="contact-card-title">好友申请（{{ store.applications.length }}）</div>
      <div v-for="app in store.applications" :key="app.request_id" class="friend-row">
        <div class="friend-info">
          <div class="conv-avatar">{{ initialOf(store.displayName(app.from_id)) }}</div>
          <div>
            <div>{{ store.displayName(app.from_id) }}</div>
            <div style="font-size: 12px; color: #909399">{{ app.message || "请求加你为好友" }}</div>
          </div>
        </div>
        <div>
          <el-button size="small" type="primary" @click="onRespond(app.request_id, 'accept')">同意</el-button>
          <el-button size="small" @click="onRespond(app.request_id, 'reject')">拒绝</el-button>
        </div>
      </div>
    </el-card>

    <el-card class="contact-card" shadow="never">
      <div class="contact-card-title">好友列表（{{ store.friends.length }}）</div>
      <el-empty v-if="store.friends.length === 0" description="暂无好友" :image-size="60" />
      <div v-for="f in store.friends" :key="f.peer_id" class="friend-row">
        <div class="friend-info">
          <div class="conv-avatar">{{ initialOf(store.displayName(f.peer_id)) }}</div>
          <div>
            <div>{{ store.displayName(f.peer_id) }}</div>
            <div style="font-size: 12px; color: #909399">{{ f.peer_id }}</div>
          </div>
        </div>
        <div>
          <el-button size="small" type="primary" plain @click="goChat(f.peer_id)">发消息</el-button>
          <el-button size="small" type="danger" plain @click="onRemove(f.peer_id)">删除</el-button>
        </div>
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { useIMStore } from "@/stores/im";
import { initialOf } from "@/utils/format";

const store = useIMStore();
const router = useRouter();

const addForm = reactive({ toUserId: "", message: "" });
const adding = ref(false);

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
    addForm.toUserId = "";
    addForm.message = "";
  } catch (err) {
    ElMessage.error(`申请失败：${err instanceof Error ? err.message : String(err)}`);
  } finally {
    adding.value = false;
  }
}

async function onRespond(requestId: string, action: "accept" | "reject") {
  try {
    await store.respondFriend(requestId, action);
    ElMessage.success(action === "accept" ? "已同意" : "已拒绝");
  } catch (err) {
    ElMessage.error(`操作失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

async function onRemove(peerId: string) {
  try {
    await store.removeFriend(peerId);
    ElMessage.success("已删除好友");
  } catch (err) {
    ElMessage.error(`删除失败：${err instanceof Error ? err.message : String(err)}`);
  }
}

function goChat(peerId: string) {
  router.push(`/chat/${encodeURIComponent(peerId)}`);
}
</script>
