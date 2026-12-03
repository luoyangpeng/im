<template>
  <div class="page-card">
    <h2 class="page-title">群组管理</h2>
    <div class="toolbar">
      <el-input v-model="filters.q" placeholder="按 ID/名称前缀" style="width: 200px" clearable />
      <el-select v-model="filters.type" clearable placeholder="类型" style="width: 140px">
        <el-option label="Work" value="Work" />
        <el-option label="Public" value="Public" />
        <el-option label="Meeting" value="Meeting" />
        <el-option label="AVChatRoom" value="AVChatRoom" />
      </el-select>
      <el-select v-model="filters.status" style="width: 140px">
        <el-option label="正常" value="normal" />
        <el-option label="已解散" value="dismissed" />
        <el-option label="全部" value="all" />
      </el-select>
      <el-button type="primary" :loading="loading" @click="loadGroups">查询</el-button>
      <el-button type="success" @click="showCreate = true">创建群</el-button>
    </div>

    <el-table :data="groups" stripe border @row-click="onSelect">
      <el-table-column prop="group_id" label="Group ID" min-width="220" />
      <el-table-column prop="name" label="名称" min-width="140" />
      <el-table-column prop="type" label="类型" width="110" />
      <el-table-column prop="owner_id" label="群主" width="120" />
      <el-table-column prop="member_count" label="成员数" width="90" />
      <el-table-column prop="status" label="状态" width="100" />
      <el-table-column label="操作" width="220" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click.stop="openDetail(row.group_id)">详情</el-button>
          <el-button link type="danger" @click.stop="dismiss(row.group_id)">解散</el-button>
        </template>
      </el-table-column>
    </el-table>
    <div class="toolbar" style="margin-top: 12px">
      <el-button :disabled="!hasMore" @click="loadMore">加载更多</el-button>
    </div>

    <el-drawer v-model="detailOpen" size="52%" :title="`群详情 ${detail?.group_id || ''}`">
      <template v-if="detail">
        <el-descriptions :column="2" border>
          <el-descriptions-item label="名称">{{ detail.name }}</el-descriptions-item>
          <el-descriptions-item label="类型">{{ detail.type }}</el-descriptions-item>
          <el-descriptions-item label="群主">{{ detail.owner_id }}</el-descriptions-item>
          <el-descriptions-item label="成员数">{{ detail.member_count }}</el-descriptions-item>
          <el-descriptions-item label="公告" :span="2">{{ detail.notification || "-" }}</el-descriptions-item>
        </el-descriptions>

        <el-divider>成员</el-divider>
        <div class="toolbar">
          <el-input v-model="memberIDs" placeholder="加减员：user1,user2" style="width: 260px" />
          <el-button @click="mutateMembers('add')">加人</el-button>
          <el-button type="warning" @click="mutateMembers('remove')">踢人</el-button>
        </div>
        <el-table :data="members" size="small" border>
          <el-table-column prop="user_id" label="UserID" />
          <el-table-column prop="role" label="角色" width="100" />
          <el-table-column prop="mute_until" label="禁言至" width="120" />
          <el-table-column label="操作" width="200">
            <template #default="{ row }">
              <el-button link @click="mute(row.user_id, 3600)">禁言1h</el-button>
              <el-button link @click="mute(row.user_id, 0)">解禁</el-button>
              <el-button link @click="setRole(row.user_id, row.role === 'Admin' ? 'Member' : 'Admin')">
                {{ row.role === "Admin" ? "降为成员" : "设管理员" }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>

        <el-divider>转让群主</el-divider>
        <div class="toolbar">
          <el-input v-model="newOwner" placeholder="new_owner_id" style="width: 220px" />
          <el-button type="primary" @click="transfer">转让</el-button>
        </div>
      </template>
    </el-drawer>

    <el-dialog v-model="showCreate" title="创建群" width="520px">
      <el-form label-width="100px">
        <el-form-item label="群主"><el-input v-model="createForm.owner_id" /></el-form-item>
        <el-form-item label="名称"><el-input v-model="createForm.name" /></el-form-item>
        <el-form-item label="类型">
          <el-select v-model="createForm.type" style="width: 100%">
            <el-option label="Work" value="Work" />
            <el-option label="Public" value="Public" />
            <el-option label="Meeting" value="Meeting" />
            <el-option label="AVChatRoom" value="AVChatRoom" />
          </el-select>
        </el-form-item>
        <el-form-item label="初始成员">
          <el-input v-model="createForm.member_ids" placeholder="逗号分隔 UserID" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="showCreate = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="createGroup">创建</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { adminFetch } from "@/api/client";

const loading = ref(false);
const groups = ref<any[]>([]);
const cursor = ref("");
const hasMore = ref(false);
const filters = reactive({ q: "", type: "", status: "normal" });

const detailOpen = ref(false);
const detail = ref<any>(null);
const members = ref<any[]>([]);
const memberIDs = ref("");
const newOwner = ref("");

const showCreate = ref(false);
const creating = ref(false);
const createForm = reactive({ owner_id: "", name: "", type: "Work", member_ids: "" });

async function loadGroups(reset = true) {
  loading.value = true;
  if (reset) {
    cursor.value = "";
    groups.value = [];
  }
  const res = await adminFetch<{ groups: any[]; has_more: boolean; next_cursor?: string }>("GET", "/v1/admin/groups", {
    query: {
      q: filters.q,
      type: filters.type,
      status: filters.status,
      cursor: cursor.value,
      limit: 50,
    },
  });
  loading.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "查询失败");
    return;
  }
  groups.value = reset ? res.data.groups || [] : [...groups.value, ...(res.data.groups || [])];
  hasMore.value = !!res.data.has_more;
  cursor.value = res.data.next_cursor || "";
}

function loadMore() {
  loadGroups(false);
}

async function openDetail(groupID: string) {
  const res = await adminFetch("GET", `/v1/admin/groups/${encodeURIComponent(groupID)}`);
  if (res.code !== 0) {
    ElMessage.error(res.msg || "获取详情失败");
    return;
  }
  detail.value = res.data;
  detailOpen.value = true;
  const mem = await adminFetch<{ members: any[] }>("GET", `/v1/admin/groups/${encodeURIComponent(groupID)}/members`, {
    query: { limit: 100 },
  });
  members.value = mem.code === 0 ? mem.data.members || [] : [];
}

function onSelect(row: any) {
  openDetail(row.group_id);
}

async function dismiss(groupID: string) {
  try {
    await ElMessageBox.confirm(`确认解散群 ${groupID}？此操作不可恢复。`, "危险操作", { type: "warning" });
  } catch {
    return;
  }
  const res = await adminFetch("DELETE", `/v1/admin/groups/${encodeURIComponent(groupID)}`);
  if (res.code !== 0) ElMessage.error(res.msg || "解散失败");
  else {
    ElMessage.success("已解散");
    detailOpen.value = false;
    await loadGroups();
  }
}

async function mutateMembers(op: "add" | "remove") {
  if (!detail.value?.group_id) return;
  const user_ids = memberIDs.value
    .split(/[,，\s]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  if (!user_ids.length) return;
  const res = await adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(detail.value.group_id)}/members`, {
    body: { op, user_ids },
  });
  if (res.code !== 0) ElMessage.error(res.msg || "操作失败");
  else {
    ElMessage.success("已提交");
    await openDetail(detail.value.group_id);
  }
}

async function mute(userID: string, muteSeconds: number) {
  if (!detail.value?.group_id) return;
  const res = await adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(detail.value.group_id)}/mute`, {
    body: { user_id: userID, mute_seconds: muteSeconds },
  });
  if (res.code !== 0) ElMessage.error(res.msg || "禁言失败");
  else {
    ElMessage.success("已更新禁言");
    await openDetail(detail.value.group_id);
  }
}

async function setRole(userID: string, role: string) {
  if (!detail.value?.group_id) return;
  const res = await adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(detail.value.group_id)}/roles`, {
    body: { user_id: userID, role },
  });
  if (res.code !== 0) ElMessage.error(res.msg || "设置角色失败");
  else {
    ElMessage.success("角色已更新");
    await openDetail(detail.value.group_id);
  }
}

async function transfer() {
  if (!detail.value?.group_id || !newOwner.value.trim()) return;
  try {
    await ElMessageBox.confirm(`确认将群主转让给 ${newOwner.value}？`, "危险操作", { type: "warning" });
  } catch {
    return;
  }
  const res = await adminFetch("POST", `/v1/admin/groups/${encodeURIComponent(detail.value.group_id)}/transfer`, {
    body: { new_owner_id: newOwner.value.trim() },
  });
  if (res.code !== 0) ElMessage.error(res.msg || "转让失败");
  else {
    ElMessage.success("已转让");
    await openDetail(detail.value.group_id);
  }
}

async function createGroup() {
  creating.value = true;
  const member_ids = createForm.member_ids
    .split(/[,，\s]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  const res = await adminFetch("POST", "/v1/admin/groups", {
    body: {
      owner_id: createForm.owner_id,
      name: createForm.name,
      type: createForm.type,
      member_ids,
    },
  });
  creating.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "创建失败");
    return;
  }
  ElMessage.success("创建成功");
  showCreate.value = false;
  await loadGroups();
}

onMounted(() => loadGroups());
</script>
