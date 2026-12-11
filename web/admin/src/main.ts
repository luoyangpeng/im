/**
 * web/admin 入口：初始化主题、创建 Vue 应用。
 */
import { createApp } from "vue";
import { createPinia } from "pinia";

import App from "./App.vue";
import router from "./router";
import { initTheme } from "./ui/theme";

import "./styles/base.css";
import "./styles/components.css";
import "./styles/pages.css";

initTheme();

const app = createApp(App);
app.use(createPinia());
app.use(router);
app.mount("#app");
