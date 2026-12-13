import { createRouter, createWebHashHistory } from "vue-router";
import { useIMStore } from "@/stores/im";

// 使用 hash 路由，构建产物可直接以任意静态目录托管，无需服务端 rewrite。
const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: "/login",
      name: "login",
      component: () => import("@/views/LoginView.vue"),
      meta: { public: true },
    },
    {
      path: "/",
      component: () => import("@/layouts/MainLayout.vue"),
      children: [
        { path: "", redirect: "/conversations" },
        // 子路由仅驱动 MainLayout 状态；界面由 ChatLayout 三栏结构渲染。
        { path: "conversations", name: "conversations", component: () => import("@/views/BlankView.vue") },
        { path: "chat/:peer", name: "chat", component: () => import("@/views/BlankView.vue"), props: true },
        { path: "contacts", name: "contacts", component: () => import("@/views/BlankView.vue") },
        { path: "call", name: "call", component: () => import("@/views/BlankView.vue") },
      ],
    },
  ],
});

// 应用启动后先尝试用 sessionStorage 中的 UserSig 自动重连一次。
let restoreTried = false;

router.beforeEach(async (to) => {
  if (to.meta.public) return true;
  const store = useIMStore();
  if (!restoreTried) {
    restoreTried = true;
    await store.tryRestore();
  }
  if (!store.loggedIn) {
    return { name: "login", query: { redirect: to.fullPath } };
  }
  return true;
});

export default router;
