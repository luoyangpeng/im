# 自建 IM Web Demo

对标腾讯云 IM Demo 的 Web 端快速跑通工程（Vue 3 + Element Plus + Pinia + vue-router + Vite）。

## 跑通步骤

```bash
# 前置：服务端已启动（见 demo/README.md）
cd demo/web
pnpm install
pnpm dev        # http://localhost:5174
```

登录页默认值（`ws://127.0.0.1:8080/ws` / `10001` / `dev_secret_change_me`）开箱即用，两个浏览器窗口分别登录 `u_a` / `u_b` 即可互测全部功能。

## 目录说明

- `src/stores/im.ts`：Pinia 全局状态层，桥接 `SelfHostedIMClient` 事件到响应式状态，含 `av.*` 通话状态机。
- `src/views/LoginView.vue`：连接信息表单 + `genTestUserSig` 本地签发登录（仅调试）。
- `src/views/ConversationView.vue`：会话列表（未读角标 / 置顶 / 免打扰 / 删除 / 发起新会话）。
- `src/views/ChatView.vue`：漫游加载、文本/图片发送、撤回、已读回执、音视频呼叫入口。
- `src/views/ContactView.vue`：好友申请处理、好友列表、添加好友。
- `src/views/CallView.vue`：通话状态机 UI（呼出/通话中计时/挂断），媒体为 mock Token 占位。
- `src/layouts/MainLayout.vue`：侧边导航 + 全局来电弹窗 + 被踢下线处理。

## SDK 引用方式

通过 `vite.config.ts` 的 alias 直接引用仓库内 SDK 源码，无需预构建：

- `@im/ts-core` → `../../sdks/ts-core/src/index.ts`
- `@im/web` → `../../sdks/web/src`
