<template>
  <div class="page-card">
    <h2 class="page-title">内容审核</h2>
    <el-tabs>
      <el-tab-pane label="词库">
        <el-form label-width="100px" style="max-width: 720px">
          <el-form-item label="操作">
            <el-radio-group v-model="wordOp">
              <el-radio-button label="upsert">新增/更新</el-radio-button>
              <el-radio-button label="delete">删除</el-radio-button>
            </el-radio-group>
          </el-form-item>
          <el-form-item label="敏感词">
            <el-input v-model="wordsText" type="textarea" :rows="6" placeholder="每行一个词" />
          </el-form-item>
          <el-form-item label="匹配模式">
            <el-select v-model="matchMode" style="width: 200px">
              <el-option label="exact" value="exact" />
              <el-option label="fuzzy" value="fuzzy" />
            </el-select>
          </el-form-item>
          <el-form-item label="动作">
            <el-select v-model="wordAction" style="width: 200px">
              <el-option label="block" value="block" />
              <el-option label="replace" value="replace" />
            </el-select>
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingWords" @click="saveWords">提交词库</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="策略">
        <el-form label-width="120px" style="max-width: 640px">
          <el-form-item label="启用">
            <el-switch v-model="strategy.enabled" />
          </el-form-item>
          <el-form-item label="失败模式">
            <el-select v-model="strategy.fail_mode" style="width: 200px">
              <el-option label="open" value="open" />
              <el-option label="closed" value="closed" />
            </el-select>
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingStrategy" @click="saveStrategy">保存策略</el-button>
          </el-form-item>
        </el-form>
      </el-tab-pane>
      <el-tab-pane label="命中记录">
        <div class="toolbar">
          <el-input v-model="hitFrom" placeholder="from_id 可选" style="width: 200px" clearable />
          <el-button type="primary" :loading="loadingHits" @click="loadHits">查询</el-button>
        </div>
        <el-table :data="hits" stripe border>
          <el-table-column prop="msg_id" label="MsgID" min-width="180" />
          <el-table-column prop="chat_type" label="类型" width="90" />
          <el-table-column prop="from_id" label="From" width="120" />
          <el-table-column prop="action" label="动作" width="100" />
          <el-table-column prop="scene" label="场景" width="120" />
          <el-table-column prop="created_at" label="时间" min-width="160" />
        </el-table>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { adminFetch } from "@/api/client";

const wordOp = ref("upsert");
const wordsText = ref("");
const matchMode = ref("exact");
const wordAction = ref("block");
const savingWords = ref(false);
const savingStrategy = ref(false);
const loadingHits = ref(false);
const hitFrom = ref("");
const hits = ref<any[]>([]);
const strategy = reactive({
  enabled: true,
  fail_mode: "open",
  sync: { text_words: true },
  async: { rich_media: true },
  actions: { on_hit: "block" },
});

async function saveWords() {
  const words = wordsText.value
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((word) => ({
      word,
      match_mode: matchMode.value,
      label: "default",
      action: wordAction.value,
      enabled: true,
    }));
  if (!words.length) {
    ElMessage.warning("请输入敏感词");
    return;
  }
  savingWords.value = true;
  const res = await adminFetch("POST", "/v1/admin/moderation/words", {
    body: { op: wordOp.value, words },
  });
  savingWords.value = false;
  if (res.code !== 0) ElMessage.error(res.msg || "提交失败");
  else ElMessage.success("词库已更新");
}

async function saveStrategy() {
  savingStrategy.value = true;
  const res = await adminFetch("POST", "/v1/admin/moderation/strategies", {
    body: {
      enabled: strategy.enabled,
      fail_mode: strategy.fail_mode,
      sync: strategy.sync,
      async: strategy.async,
      actions: strategy.actions,
    },
  });
  savingStrategy.value = false;
  if (res.code !== 0) ElMessage.error(res.msg || "保存失败");
  else ElMessage.success("策略已保存");
}

async function loadHits() {
  loadingHits.value = true;
  const res = await adminFetch<{ hits?: any[] } | any[]>("GET", "/v1/admin/moderation/hits", {
    query: { from_id: hitFrom.value || undefined, limit: 50 },
  });
  loadingHits.value = false;
  if (res.code !== 0) {
    ElMessage.error(res.msg || "查询失败");
    hits.value = [];
    return;
  }
  const data = res.data as any;
  hits.value = data?.hits || (Array.isArray(data) ? data : []);
}
</script>
