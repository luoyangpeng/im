<template>
  <div class="page-card">
    <h2 class="page-title">账号管理</h2>
    <el-tabs>
      <el-tab-pane label="查询 / 封禁">
        <div class="toolbar">
          <el-input v-model="userID" placeholder="UserID" style="width: 240px" clearable />
          <el-button type="primary" :loading="querying" @click="queryAccount">查询</el-button>
          <el-button type="danger" :disabled="!userID" @click="invalidate(true)">封禁并踢下线</el-button>
          <el-button :disabled="!userID" @click="invalidate(false)">仅失效登录态</el-button>
        </div>
        <el-descriptions v-if="account" :column="2" border>
          <el-descriptions-item label="UserID">{{ account.user_id || userID }}</el-descriptions-item>
          <el-descriptions-item label="状态">{{ account.status || "-" }}</el-descriptions-item>
          <el-descriptions-item label="详情" :span="2">
            <pre class="json">{{ JSON.stringify(account, null, 2) }}</pre>
          </el-descriptions-item>
        </el-descriptions>
      </el-tab-pane>
      <el-tab-pane label="批量导入">
        <el-input v-model="importText" type="textarea" :rows="8" placeholder="每行一个 UserID" />
        <div class="toolbar" style="margin-top: 12px">
          <el-button type="primary" :loading="importing" @click="importAccounts">导入</el-button>
        </div>
        <pre v-if="importResult" class="json">{{ importResult }}</pre>
      </el-tab-pane>
      <el-tab-pane label="资料更新">
        <el-form label-width="100px" style="max-width: 520px">
          <el-form-item label="UserID">
            <el-input v-model="profileUser" />
          </el-form-item>
          <el-form-item label="昵称">
            <el-input v-model="profileNick" />
          </el-form-item>
          <el-form-item label="头像 URL">
            <el-input v-model="profileFace" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingProfile" @click="saveProfile">保存资料</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { adminFetch } from "@/api/client";

const userID = ref("");
const querying = ref(false);
const account = ref<Record<string, unknown> | null>(null);
const importText = ref("");
const importing = ref(false);
const importResult = ref("");
const profileUser = ref("");
const profileNick = ref("");
const profileFace = ref("");
const savingProfile = ref(false);

async function queryAccount() {
  if (!userID.value.trim()) return;
  querying.value = true;
  const res = await adminFetch<Record<string, unknown>>("GET", `/v1/admin/accounts/${encodeURIComponent(userID.value.trim())}`);
  querying.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "查询失败");
    account.value = null;
    return;
  }
  account.value = res.data;
}

async function invalidate(disable: boolean) {
  const uid = userID.value.trim();
  if (!uid) return;
  try {
    await ElMessageBox.confirm(
      disable ? `确认封禁账号 ${uid} 并踢下线？` : `确认失效 ${uid} 的登录态？`,
      "危险操作",
      { type: "warning" },
    );
  } catch {
    return;
  }
  const res = await adminFetch("POST", "/v1/admin/accounts/invalidate", {
    body: { user_id: uid, disable },
  });
  if (res.code !== 0) {
    ElMessage.error(res.msg || "操作失败");
    return;
  }
  ElMessage.success("已执行");
  await queryAccount();
}

async function importAccounts() {
  const ids = importText.value
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
  if (!ids.length) {
    ElMessage.warning("请输入至少 1 个 UserID");
    return;
  }
  importing.value = true;
  const res = await adminFetch("POST", "/v1/admin/accounts/import", { body: { user_ids: ids } });
  importing.value = false;
  importResult.value = JSON.stringify(res, null, 2);
  if (res.code !== 0) ElMessage.error(res.msg || "导入失败");
  else ElMessage.success("导入完成");
}

async function saveProfile() {
  if (!profileUser.value.trim()) return;
  savingProfile.value = true;
  const res = await adminFetch("PUT", `/v1/admin/profiles/${encodeURIComponent(profileUser.value.trim())}`, {
    body: {
      nick: profileNick.value,
      face_url: profileFace.value,
    },
  });
  savingProfile.value = false;
  if (res.code !== 0) ElMessage.error(res.msg || "保存失败");
  else ElMessage.success("资料已更新");
}
</script>

<style scoped>
.json {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 12px;
}
</style>
