<template>
  <div class="page-card">
    <h2 class="page-title">消息运维</h2>
    <el-tabs>
      <el-tab-pane label="单聊代发">
        <el-form label-width="100px" style="max-width: 640px">
          <el-form-item label="From"><el-input v-model="c2c.from" /></el-form-item>
          <el-form-item label="To"><el-input v-model="c2c.to" /></el-form-item>
          <el-form-item label="文本"><el-input v-model="c2c.text" type="textarea" :rows="3" /></el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="sendingC2C" @click="sendC2C">发送</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="群聊代发">
        <el-form label-width="100px" style="max-width: 640px">
          <el-form-item label="From"><el-input v-model="group.from" /></el-form-item>
          <el-form-item label="Group ID"><el-input v-model="group.group_id" /></el-form-item>
          <el-form-item label="文本"><el-input v-model="group.text" type="textarea" :rows="3" /></el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="sendingGroup" @click="sendGroup">发送</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="历史查询">
        <el-radio-group v-model="histType" style="margin-bottom: 12px">
          <el-radio-button label="c2c">单聊</el-radio-button>
          <el-radio-button label="group">群聊</el-radio-button>
        </el-radio-group>
        <div class="toolbar" v-if="histType === 'c2c'">
          <el-input v-model="hist.from_id" placeholder="from_id" style="width: 160px" />
          <el-input v-model="hist.to_id" placeholder="to_id" style="width: 160px" />
          <el-input-number v-model="hist.start_seq" :min="0" />
          <el-button type="primary" :loading="loadingHist" @click="loadHistory">查询</el-button>
        </div>
        <div class="toolbar" v-else>
          <el-input v-model="hist.group_id" placeholder="group_id" style="width: 260px" />
          <el-input-number v-model="hist.start_seq" :min="0" />
          <el-button type="primary" :loading="loadingHist" @click="loadHistory">查询</el-button>
        </div>
        <el-table :data="messages" stripe border>
          <el-table-column prop="msg_id" label="MsgID" min-width="180" />
          <el-table-column prop="from_id" label="From" width="120" />
          <el-table-column prop="msg_seq" label="Seq" width="90" />
          <el-table-column prop="msg_type" label="Type" width="80" />
          <el-table-column prop="status" label="状态" width="100" />
          <el-table-column label="内容" min-width="200">
            <template #default="{ row }">{{ formatContent(row.content) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="100" fixed="right">
            <template #default="{ row }">
              <el-button link type="danger" @click="revoke(row.msg_id)">撤回</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>
      <el-tab-pane label="强制撤回">
        <div class="toolbar">
          <el-input v-model="revokeID" placeholder="msg_id" style="width: 320px" />
          <el-select v-model="revokeType" style="width: 140px">
            <el-option label="自动探测" value="" />
            <el-option label="单聊" value="c2c" />
            <el-option label="群聊" value="group" />
          </el-select>
          <el-button type="danger" @click="revoke(revokeID)">强制撤回</el-button>
        </div>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { adminFetch } from "@/api/client";

const sendingC2C = ref(false);
const sendingGroup = ref(false);
const loadingHist = ref(false);
const histType = ref<"c2c" | "group">("c2c");
const messages = ref<any[]>([]);
const revokeID = ref("");
const revokeType = ref("");

const c2c = reactive({ from: "", to: "", text: "" });
const group = reactive({ from: "", group_id: "", text: "" });
const hist = reactive({ from_id: "", to_id: "", group_id: "", start_seq: 0 });

function formatContent(content: unknown) {
  if (!content || typeof content !== "object") return String(content ?? "");
  const c = content as Record<string, unknown>;
  if (typeof c.text === "string") return c.text;
  return JSON.stringify(content);
}

async function sendC2C() {
  sendingC2C.value = true;
  const res = await adminFetch("POST", "/v1/admin/messages/c2c", {
    body: { from: c2c.from, to: c2c.to, type: 1, content: { text: c2c.text } },
  });
  sendingC2C.value = false;
  if (res.code !== 0) ElMessage.error(res.msg || "发送失败");
  else ElMessage.success(`已发送 msg_id=${(res.data as any)?.msg_id || "-"}`);
}

async function sendGroup() {
  sendingGroup.value = true;
  const res = await adminFetch("POST", "/v1/admin/messages/group", {
    body: { from: group.from, group_id: group.group_id, type: 1, content: { text: group.text } },
  });
  sendingGroup.value = false;
  if (res.code !== 0) ElMessage.error(res.msg || "发送失败");
  else ElMessage.success(`已发送 msg_id=${(res.data as any)?.msg_id || "-"}`);
}

async function loadHistory() {
  loadingHist.value = true;
  let res;
  if (histType.value === "c2c") {
    res = await adminFetch<{ messages?: any[] }>("GET", "/v1/admin/messages/c2c", {
      query: { from_id: hist.from_id, to_id: hist.to_id, start_seq: hist.start_seq, limit: 50 },
    });
  } else {
    res = await adminFetch<{ messages?: any[] }>(
      "GET",
      `/v1/admin/messages/group/${encodeURIComponent(hist.group_id)}`,
      { query: { start_seq: hist.start_seq, limit: 50 } },
    );
  }
  loadingHist.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "查询失败");
    messages.value = [];
    return;
  }
  messages.value = res.data?.messages || (Array.isArray(res.data) ? (res.data as any[]) : []);
}

async function revoke(msgID: string) {
  if (!msgID) return;
  try {
    await ElMessageBox.confirm(`确认强制撤回消息 ${msgID}？`, "危险操作", { type: "warning" });
  } catch {
    return;
  }
  const body: Record<string, string> = { msg_id: msgID };
  if (revokeType.value) body.chat_type = revokeType.value;
  else if (histType.value) body.chat_type = histType.value;
  const res = await adminFetch("POST", "/v1/admin/messages/revoke", { body });
  if (res.code !== 0) ElMessage.error(res.msg || "撤回失败");
  else ElMessage.success("已撤回");
}
</script>
