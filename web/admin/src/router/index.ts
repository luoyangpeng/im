/**
 * 管理后台路由：/admin/ base，登录守卫，10 个业务页面。
 */
import { createRouter, createWebHistory } from "vue-router";

import AdminLayout from "@/layouts/AdminLayout.vue";
import { isConfigured, loadSession } from "@/session";

const router = createRouter({
  history: createWebHistory("/admin/"),
  routes: [
    {
      path: "/login",
      name: "login",
      component: () => import("@/views/LoginView.vue"),
      meta: { title: "登录" },
    },
    {
      path: "/",
      component: AdminLayout,
      redirect: { name: "dashboard" },
      children: [
        {
          path: "dashboard",
          name: "dashboard",
          component: () => import("@/views/DashboardView.vue"),
          meta: { title: "数据概览" },
        },
        {
          path: "users",
          name: "users",
          component: () => import("@/views/UsersView.vue"),
          meta: { title: "用户管理" },
        },
        {
          path: "messages",
          name: "messages",
          component: () => import("@/views/MessagesView.vue"),
          meta: { title: "消息管理" },
        },
        {
          path: "groups",
          name: "groups",
          component: () => import("@/views/GroupsView.vue"),
          meta: { title: "群组管理" },
        },
        {
          path: "moderation",
          name: "moderation",
          component: () => import("@/views/ModerationView.vue"),
          meta: { title: "内容审核" },
        },
        {
          path: "calls",
          name: "calls",
          component: () => import("@/views/CallsView.vue"),
          meta: { title: "音视频通话" },
        },
        {
          path: "desk",
          name: "desk",
          component: () => import("@/views/DeskView.vue"),
          meta: { title: "客服中心" },
        },
        {
          path: "push",
          name: "push",
          component: () => import("@/views/PushView.vue"),
          meta: { title: "推送运营" },
        },
        {
          path: "appconfig",
          name: "appconfig",
          component: () => import("@/views/AppConfigView.vue"),
          meta: { title: "应用配置" },
        },
        {
          path: "system",
          name: "system",
          component: () => import("@/views/SystemView.vue"),
          meta: { title: "系统管理" },
        },
      ],
    },
    { path: "/:pathMatch(.*)*", redirect: { name: "dashboard" } },
  ],
});

router.beforeEach((to) => {
  const configured = isConfigured(loadSession());
  if (to.name !== "login" && !configured) {
    return { name: "login", query: to.fullPath !== "/" ? { redirect: to.fullPath } : {} };
  }
  return true;
});

router.afterEach((to) => {
  const title = (to.meta?.title as string) || "";
  document.title = title ? `${title} · Nebula IM 管理控制台` : "Nebula IM · 管理控制台";
});

export default router;
