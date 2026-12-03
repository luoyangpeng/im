<template>
  <div class="page-card">
    <h2 class="page-title">概览</h2>
    <el-row :gutter="16">
      <el-col :span="8" v-for="card in cards" :key="card.title">
        <el-card shadow="hover" class="stat-card" @click="$router.push(card.to)">
          <div class="stat-title">{{ card.title }}</div>
          <div class="stat-desc">{{ card.desc }}</div>
        </el-card>
      </el-col>
    </el-row>
    <el-divider />
    <div class="toolbar">
      <el-button type="primary" :loading="loading" @click="refresh">刷新健康检查</el-button>
      <span class="muted">连接状态：{{ store.connected ? "已连接" : "未探测" }}</span>
    </div>
    <el-input v-model="healthText" type="textarea" :rows="12" readonly />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useSessionStore } from "@/stores/session";

const store = useSessionStore();
const loading = ref(false);
const healthText = ref("");

const cards = [
  { title: "应用配置", desc: "多端登录 / 功能开关 / 回调", to: "/app" },
  { title: "账号管理", desc: "导入、查询、封禁与踢下线", to: "/accounts" },
  { title: "消息运维", desc: "单聊/群聊代发、历史、强制撤回", to: "/messages" },
  { title: "群组管理", desc: "建群、成员、禁言、转让、解散", to: "/groups" },
  { title: "内容审核", desc: "策略、词库、命中记录", to: "/moderation" },
  { title: "运营推送", desc: "用户标签与 Campaign", to: "/push" },
];

async function refresh() {
  loading.value = true;
  await store.probe();
  healthText.value = JSON.stringify(store.health, null, 2);
  loading.value = false;
}

onMounted(refresh);
</script>

<style scoped>
.stat-card {
  margin-bottom: 16px;
  cursor: pointer;
}
.stat-title {
  font-weight: 600;
  margin-bottom: 6px;
}
.stat-desc {
  color: #6b7280;
  font-size: 13px;
}
</style>
