# IM 管理后台（S17 Nebula UI 1:1 还原）

Vue 3 + TypeScript + Vite + Vue Router + Pinia，**无 Element Plus**；设计系统（深色主题 / SVG 图表 / 抽屉、弹窗、Toast 组件）1:1 移植自 Nebula UI 设计稿，浏览器侧计算 AdminSig，直连 `/v1/admin/*` 与 `/v1/desk/*`。

## 页面清单（10 页）

| 路由 | 页面 | 数据源 |
| --- | --- | --- |
| `/dashboard` | 数据概览（统计卡 / 趋势 / 平台分布 / 新增用户 / 实时动态 / 群组 TOP5） | `GET /v1/admin/dashboard/*` |
| `/users` | 用户管理（账号列表 / 在线状态 / 标签 / 设备 / 封禁 / 代改资料 / 批量导入） | `/v1/admin/accounts`、`/presence`、用户标签与设备接口 |
| `/messages` | 消息管理（C2C / 群聊漫游、上下文抽屉、强制撤回、代发 / 批量代发 / 群代发） | `/v1/admin/messages*` |
| `/groups` | 群组管理（列表 / 成员 / 禁言 / 转让 / 解散 / 建群 / 群消息漫游） | `/v1/admin/groups*` |
| `/moderation` | 内容审核（命中工作台 / 词库 / 策略配置） | `/v1/admin/moderation/*` |
| `/calls` | 音视频通话（统计卡 / 类型与质量过滤 / 通话记录） | `/v1/admin/calls`、`/calls/stats` |
| `/desk` | 客服中心（会话看板 / 转接 / Bot FAQ 与知识库） | `/v1/desk/*` |
| `/push` | 推送运营（Campaign 列表与新建 / 标签统计 / 设备解绑） | `/v1/admin/push/*` |
| `/appconfig` | 应用配置（功能开关 / 多端登录策略 / 回调配置） | `/v1/admin/apps/:id/config`、`/callback` |
| `/system` | 系统管理（灰度迁移 / 操作日志 / 集群与密钥） | `/v1/admin/bridge/routes`、`/audit-logs`、`/nodes`、`/keys` |

无后端能力的局部区块（好友 / 黑名单、入群申请审批、密钥在线轮换、Desk 会话聊天记录等）以静态占位渲染，代码内标记 `// TODO(S17): ...`。

## 开发

```bash
cd web/admin
pnpm install
pnpm dev
```

打开 `http://127.0.0.1:5173/admin/`，Vite 会将 `/v1`、`/healthz` 代理到 IM `:8080`。

## 构建与托管

```bash
pnpm build
```

产物输出到 `web/admin/dist`（`vue-tsc --noEmit` 严格类型检查通过后构建）。配置 `admin.ui_dir: "web/admin/dist"` 后由 IM 进程托管到 `GET /admin/`（含 SPA fallback）。

## 目录结构

- `src/styles/`：设计系统 CSS（`base` / `components` / `pages`，`data-theme` 明暗切换）
- `src/icons.ts`：SVG 图标集；`src/utils/charts.ts`：SVG 图表（line / bar / donut / sparkline）
- `src/ui/`：命令式弹层助手（`toast` / `openModal` / `confirmModal` / `openDrawer`）与主题、HTML 片段助手
- `src/api/admin.ts`：`/v1/admin/*` 类型化封装（信封 `{code,msg,data}`）
- `src/api/desk.ts`：`/v1/desk/*` 封装（信封 `{code,msg,body}`）
- `src/layouts/AdminLayout.vue`：侧边栏 + 顶栏（全局搜索 Ctrl+K / 应用切换 / 主题 / 通知抽屉）
- `src/views/`：10 个页面视图 + 登录页

## 说明

- Admin Secret 仅存 `sessionStorage`，适合开发联调；生产建议后续接 BFF 代签。
- 管理端全部写操作由后端审计中间件异步落库（`im_admin_audit_logs`），可在「系统管理 → 操作日志」查询。
- 本期未含：管理员账号 CRUD / RBAC / SSO。
