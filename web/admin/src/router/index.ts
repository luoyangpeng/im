import { createRouter, createWebHistory } from "vue-router";
import { isConfigured, loadSession } from "@/session";

const router = createRouter({
  history: createWebHistory("/admin/"),
  routes: [
    {
      path: "/login",
      name: "login",
      component: () => import("@/views/LoginView.vue"),
      meta: { public: true },
    },
    {
      path: "/",
      component: () => import("@/layouts/AdminLayout.vue"),
      children: [
        { path: "", redirect: "/overview" },
        { path: "overview", name: "overview", component: () => import("@/views/OverviewView.vue") },
        { path: "app", name: "app", component: () => import("@/views/AppConfigView.vue") },
        { path: "accounts", name: "accounts", component: () => import("@/views/AccountsView.vue") },
        { path: "messages", name: "messages", component: () => import("@/views/MessagesView.vue") },
        { path: "groups", name: "groups", component: () => import("@/views/GroupsView.vue") },
        { path: "moderation", name: "moderation", component: () => import("@/views/ModerationView.vue") },
        { path: "push", name: "push", component: () => import("@/views/PushView.vue") },
        { path: "settings", name: "settings", component: () => import("@/views/SettingsView.vue") },
      ],
    },
  ],
});

router.beforeEach((to) => {
  if (to.meta.public) return true;
  if (!isConfigured(loadSession())) {
    return { name: "login", query: { redirect: to.fullPath } };
  }
  return true;
});

export default router;
