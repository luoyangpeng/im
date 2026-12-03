<template>
  <div class="page-card">
    <h2 class="page-title">运营推送</h2>
    <el-tabs>
      <el-tab-pane label="用户标签">
        <div class="toolbar">
          <el-input v-model="tagUser" placeholder="user_id" style="width: 200px" />
          <el-input v-model="tagText" placeholder="标签，逗号分隔" style="width: 280px" />
          <el-button type="primary" @click="setTags">覆盖标签</el-button>
          <el-button @click="getTags">查询标签</el-button>
        </div>
        <el-tag v-for="t in tags" :key="t" style="margin-right: 8px">{{ t }}</el-tag>
      </el-tab-pane>
      <el-tab-pane label="创建 Campaign">
        <el-form label-width="120px" style="max-width: 640px">
          <el-form-item label="任务名"><el-input v-model="campaign.title" /></el-form-item>
          <el-form-item label="From"><el-input v-model="campaign.from_id" /></el-form-item>
          <el-form-item label="标题"><el-input v-model="campaign.content_title" /></el-form-item>
          <el-form-item label="描述"><el-input v-model="campaign.content_desc" /></el-form-item>
          <el-form-item label="标签 AND">
            <el-input v-model="campaign.tags_and" placeholder="空=全员；逗号分隔" />
          </el-form-item>
          <el-form-item label="仅在线">
            <el-switch v-model="campaign.online_only" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="creating" @click="createCampaign">创建任务</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="查询进度">
        <div class="toolbar">
          <el-input v-model="campaignID" placeholder="campaign_id" style="width: 320px" />
          <el-button type="primary" :loading="loadingCamp" @click="loadCampaign">查询</el-button>
        </div>
        <pre v-if="campaignDetail" class="json">{{ campaignDetail }}</pre>
      </el-tab-pane>
      <el-tab-pane label="设备 Token">
        <div class="toolbar">
          <el-input v-model="deviceUser" placeholder="user_id" style="width: 200px" />
          <el-button type="primary" :loading="loadingDevices" @click="loadDevices">查询设备</el-button>
        </div>
        <el-table :data="devices" border stripe>
          <el-table-column prop="device_id" label="Device ID" min-width="180" />
          <el-table-column prop="vendor" label="厂商" width="100" />
          <el-table-column prop="token" label="Token(脱敏)" min-width="140" />
          <el-table-column label="操作" width="100">
            <template #default="{ row }">
              <el-button link type="danger" @click="unbindDevice(row.device_id)">解绑</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { adminFetch } from "@/api/client";

const tagUser = ref("");
const tagText = ref("");
const tags = ref<string[]>([]);
const creating = ref(false);
const campaignID = ref("");
const loadingCamp = ref(false);
const campaignDetail = ref("");
const deviceUser = ref("");
const loadingDevices = ref(false);
const devices = ref<any[]>([]);

const campaign = reactive({
  title: "",
  from_id: "admin",
  content_title: "",
  content_desc: "",
  tags_and: "",
  online_only: true,
});

async function setTags() {
  if (!tagUser.value.trim()) return;
  const list = tagText.value
    .split(/[,，\s]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  const res = await adminFetch("PUT", `/v1/admin/users/${encodeURIComponent(tagUser.value.trim())}/tags`, {
    body: { op: "replace", tags: list },
  });
  if (res.code !== 0) ElMessage.error(res.msg || "设置失败");
  else {
    ElMessage.success("标签已更新");
    await getTags();
  }
}

async function getTags() {
  if (!tagUser.value.trim()) return;
  const res = await adminFetch<{ tags?: string[] }>(
    "GET",
    `/v1/admin/users/${encodeURIComponent(tagUser.value.trim())}/tags`,
  );
  if (res.code !== 0) {
    ElMessage.error(res.msg || "查询失败");
    return;
  }
  tags.value = res.data?.tags || [];
}

async function createCampaign() {
  creating.value = true;
  const tags_and = campaign.tags_and
    .split(/[,，\s]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  const body: Record<string, unknown> = {
    title: campaign.title,
    from_id: campaign.from_id,
    online_only: campaign.online_only,
    content: { title: campaign.content_title, desc: campaign.content_desc, data: {} },
  };
  if (tags_and.length) body.condition = { tags_and, tags_or: [], tags_not: [] };
  const res = await adminFetch<{ campaign_id?: string }>("POST", "/v1/admin/push/campaigns", { body });
  creating.value = false;
  if (res.code !== 0) ElMessage.error(res.msg || "创建失败");
  else {
    ElMessage.success(`已创建 ${res.data?.campaign_id || ""}`);
    campaignID.value = res.data?.campaign_id || "";
  }
}

async function loadCampaign() {
  if (!campaignID.value.trim()) return;
  loadingCamp.value = true;
  const res = await adminFetch("GET", `/v1/admin/push/campaigns/${encodeURIComponent(campaignID.value.trim())}`);
  loadingCamp.value = false;
  campaignDetail.value = JSON.stringify(res, null, 2);
}

async function loadDevices() {
  if (!deviceUser.value.trim()) return;
  loadingDevices.value = true;
  const res = await adminFetch<{ devices?: any[] }>("GET", "/v1/admin/push/devices", {
    query: { user_id: deviceUser.value.trim() },
  });
  loadingDevices.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "查询失败");
    devices.value = [];
    return;
  }
  devices.value = res.data?.devices || [];
}

async function unbindDevice(deviceID: string) {
  try {
    await ElMessageBox.confirm(`确认解绑设备 ${deviceID}？`, "危险操作", { type: "warning" });
  } catch {
    return;
  }
  const res = await adminFetch("DELETE", `/v1/admin/push/devices/${encodeURIComponent(deviceID)}`, {
    query: { user_id: deviceUser.value.trim() },
  });
  if (res.code !== 0) ElMessage.error(res.msg || "解绑失败");
  else {
    ElMessage.success("已解绑");
    await loadDevices();
  }
}
</script>

<style scoped>
.json {
  white-space: pre-wrap;
  word-break: break-all;
  font-size: 12px;
}
</style>
