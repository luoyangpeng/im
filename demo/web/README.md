# 自建 IM Web Demo

对标[腾讯云 Chat UIKit Vue3 桌面端](https://cloud.tencent.com/document/product/269/123108) 的 Web 快速跑通工程（Vue 3 + Element Plus + Pinia + vue-router + Vite）。

主界面采用 TUIKit `ChatLayout` 三栏结构：SideTab（会话/联系人）+ 列表面板 + 聊天区（含 ChatSetting 侧栏）。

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
- `src/layouts/MainLayout.vue`：ChatLayout 主壳（SideTab + 列表 + 聊天/联系人详情 + 来电浮层）。
- `src/components/SideTab.vue` / `ConversationList.vue` / `ContactList.vue` / `ContactInfo.vue` / `ChatSetting.vue`：对标 TUIKit 组件拆分。
- `src/views/LoginView.vue`：双栏登录页 + `genTestUserSig` 本地签发（仅调试）。
- `src/views/ChatView.vue`：ChatHeader / MessageList / MessageInput（表情、图片、音视频入口）、撤回与已读。
- `src/views/CallView.vue`：通话状态机 UI（呼出/通话中计时/挂断），媒体为 mock Token 占位。

## SDK 引用方式

通过 `vite.config.ts` 的 alias 直接引用仓库内 SDK 源码，无需预构建：

- `@im/ts-core` → `../../sdks/ts-core/src/index.ts`
- `@im/web` → `../../sdks/web/src`
