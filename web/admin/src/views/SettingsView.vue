<template>
  <div class="page-card">
    <h2 class="page-title">连接设置</h2>
    <el-form label-width="140px" style="max-width: 640px">
      <el-form-item label="API Base">
        <el-input v-model="form.apiBase" placeholder="空=同源；开发可填 http://127.0.0.1:8080" />
      </el-form-item>
      <el-form-item label="SDKAppID"><el-input v-model="form.sdkAppID" /></el-form-item>
      <el-form-item label="Admin User"><el-input v-model="form.adminUser" /></el-form-item>
      <el-form-item label="Key ID"><el-input v-model="form.keyID" /></el-form-item>
      <el-form-item label="Admin Secret">
        <el-input v-model="form.secret" type="password" show-password />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="saving" @click="save">保存并探测</el-button>
        <el-tag :type="store.connected ? 'success' : 'info'" style="margin-left: 12px">
          {{ store.connected ? "已连接" : "未连接" }}
        </el-tag>
      </el-form-item>
      <el-alert
        title="生产环境请勿在浏览器长期保存 Admin Secret；后续将提供 BFF 代签。"
        type="warning"
        show-icon
        :closable="false"
      />
    </el-form>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { useSessionStore } from "@/stores/session";

const store = useSessionStore();
const form = reactive({ ...store.session });
const saving = ref(false);

async function save() {
  saving.value = true;
  store.persist({ ...form });
  const ok = await store.probe();
  saving.value = false;
  if (!ok) ElMessage.error(store.lastError || "探测失败");
  else ElMessage.success("连接正常");
}
</script>
