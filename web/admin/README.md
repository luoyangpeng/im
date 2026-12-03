# IM 管理后台（S13 企业级一期）

Vue 3 + Element Plus + Vue Router + Pinia，浏览器侧计算 AdminSig，直连 `/v1/admin/*`。

## 功能

- 概览与健康检查
- 应用配置（多端登录 / 保留天数 / 功能开关）与回调配置
- 账号导入、查询、封禁、资料更新
- 单聊/群聊代发、历史查询、强制撤回
- 群组运维（列表、建群、成员、禁言、转让、解散）
- 内容审核（词库、策略、命中）
- 运营推送（标签、Campaign、设备解绑）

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

产物输出到 `web/admin/dist`。配置 `admin.ui_dir: "web/admin/dist"` 后由 IM 进程托管到 `GET /admin/`（含 SPA fallback）。

## 说明

- Admin Secret 仅存 `sessionStorage`，适合开发联调；生产建议后续接 BFF 代签。
- 本期未含：RBAC / SSO / 统计大盘 / Desk 坐席 UI。
