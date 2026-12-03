<template>
  <div class="page-card">
    <h2 class="page-title">应用配置</h2>
    <el-tabs v-model="tab">
      <el-tab-pane label="功能配置" name="config">
        <el-form label-width="140px" style="max-width: 640px">
          <el-form-item label="多端登录策略">
            <el-select v-model="configForm.multi_login_policy" style="width: 100%">
              <el-option label="同平台踢旧 (kick_same_platform)" value="kick_same_platform" />
              <el-option label="允许多端 (allow_multi)" value="allow_multi" />
              <el-option label="全端踢旧 (kick_all)" value="kick_all" />
            </el-select>
          </el-form-item>
          <el-form-item label="消息保留天数">
            <el-input-number v-model="configForm.retention_days" :min="1" :max="3650" />
          </el-form-item>
          <el-form-item label="已读回执">
            <el-switch v-model="flags.read_receipt" />
          </el-form-item>
          <el-form-item label="内容审核">
            <el-switch v-model="flags.moderation" />
          </el-form-item>
          <el-form-item label="智能客服 Desk">
            <el-switch v-model="flags.desk" />
          </el-form-item>
          <el-form-item label="音视频">
            <el-switch v-model="flags.av" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingConfig" @click="saveConfig">保存配置</el-button>
            <el-button :loading="loadingConfig" @click="loadConfig">重新加载</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="回调配置" name="callback">
        <el-form label-width="120px" style="max-width: 720px">
          <el-form-item label="回调 URL">
            <el-input v-model="cbForm.url" placeholder="https://example.com/callback" />
          </el-form-item>
          <el-form-item label="Secret">
            <el-input v-model="cbForm.secret" type="password" show-password placeholder="写入时填写明文；回读已脱敏" />
          </el-form-item>
          <el-form-item label="Key ID">
            <el-input v-model="cbForm.key_id" />
          </el-form-item>
          <el-form-item label="订阅事件">
            <el-select v-model="cbForm.events" multiple filterable allow-create style="width: 100%">
              <el-option label="BeforeSendMsg" value="BeforeSendMsg" />
              <el-option label="AfterSendMsg" value="AfterSendMsg" />
              <el-option label="AfterProfileChanged" value="AfterProfileChanged" />
              <el-option label="AfterFriendAdd" value="AfterFriendAdd" />
            </el-select>
          </el-form-item>
          <el-form-item label="超时 (ms)">
            <el-input-number v-model="cbForm.timeout_ms" :min="100" :max="30000" />
          </el-form-item>
          <el-form-item label="失败放行">
            <el-switch v-model="cbForm.fail_open" />
          </el-form-item>
          <el-form-item label="重试次数">
            <el-input-number v-model="cbForm.retry_max" :min="0" :max="20" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingCb" @click="saveCallback">保存回调</el-button>
            <el-button :loading="loadingCb" @click="loadCallback">重新加载</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { adminFetch } from "@/api/client";
import { useSessionStore } from "@/stores/session";

const store = useSessionStore();
const tab = ref("config");
const loadingConfig = ref(false);
const savingConfig = ref(false);
const loadingCb = ref(false);
const savingCb = ref(false);

const configForm = reactive({
  multi_login_policy: "kick_same_platform",
  retention_days: 180,
});
const flags = reactive({
  read_receipt: true,
  moderation: true,
  desk: true,
  av: true,
});
const cbForm = reactive({
  url: "",
  secret: "",
  key_id: "",
  events: [] as string[],
  timeout_ms: 2000,
  fail_open: true,
  retry_max: 3,
});

async function loadConfig() {
  loadingConfig.value = true;
  const res = await adminFetch<{
    multi_login_policy: string;
    retention_days: number;
    feature_flags: Record<string, boolean>;
  }>("GET", `/v1/admin/apps/${store.session.sdkAppID}/config`);
  loadingConfig.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "加载配置失败");
    return;
  }
  configForm.multi_login_policy = res.data.multi_login_policy || "kick_same_platform";
  configForm.retention_days = res.data.retention_days || 180;
  Object.assign(flags, {
    read_receipt: !!res.data.feature_flags?.read_receipt,
    moderation: !!res.data.feature_flags?.moderation,
    desk: !!res.data.feature_flags?.desk,
    av: !!res.data.feature_flags?.av,
  });
}

async function saveConfig() {
  savingConfig.value = true;
  const res = await adminFetch("PUT", `/v1/admin/apps/${store.session.sdkAppID}/config`, {
    body: {
      multi_login_policy: configForm.multi_login_policy,
      retention_days: configForm.retention_days,
      feature_flags: { ...flags },
    },
  });
  savingConfig.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "保存失败");
    return;
  }
  ElMessage.success("配置已保存");
}

async function loadCallback() {
  loadingCb.value = true;
  const res = await adminFetch<{
    url: string;
    secret: string;
    key_id: string;
    events: string[];
    timeout_ms: number;
    fail_open: boolean;
    retry_max: number;
  }>("GET", `/v1/admin/apps/${store.session.sdkAppID}/callback`);
  loadingCb.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "加载回调失败");
    return;
  }
  cbForm.url = res.data.url || "";
  cbForm.secret = "";
  cbForm.key_id = res.data.key_id || "";
  cbForm.events = res.data.events || [];
  cbForm.timeout_ms = res.data.timeout_ms || 2000;
  cbForm.fail_open = !!res.data.fail_open;
  cbForm.retry_max = res.data.retry_max ?? 3;
}

async function saveCallback() {
  savingCb.value = true;
  const body: Record<string, unknown> = {
    url: cbForm.url,
    key_id: cbForm.key_id,
    events: cbForm.events,
    timeout_ms: cbForm.timeout_ms,
    fail_open: cbForm.fail_open,
    retry_max: cbForm.retry_max,
  };
  if (cbForm.secret) body.secret = cbForm.secret;
  const res = await adminFetch("PUT", `/v1/admin/apps/${store.session.sdkAppID}/callback`, { body });
  savingCb.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "保存回调失败");
    return;
  }
  ElMessage.success("回调已保存");
  await loadCallback();
}

onMounted(async () => {
  await loadConfig();
  await loadCallback();
});
</script>
