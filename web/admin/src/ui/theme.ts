/**
 * 明暗主题管理（1:1 移植自设计稿 assets/js/theme.js）。
 */

const STORAGE_KEY = "im-admin-theme";

export type ThemeName = "dark" | "light";

/** getTheme 返回当前主题。 */
export function getTheme(): ThemeName {
  return document.documentElement.getAttribute("data-theme") === "light" ? "light" : "dark";
}

/** setTheme 设置主题并持久化，同时派发 themechange 事件供图表重绘。 */
export function setTheme(t: ThemeName): void {
  document.documentElement.setAttribute("data-theme", t);
  try {
    localStorage.setItem(STORAGE_KEY, t);
  } catch {
    /* 隐私模式下忽略持久化失败 */
  }
  document.dispatchEvent(new CustomEvent("themechange", { detail: t }));
}

/** toggleTheme 在明暗主题间切换。 */
export function toggleTheme(): void {
  setTheme(getTheme() === "dark" ? "light" : "dark");
}

/** initTheme 读取持久化主题（index.html 内联脚本已完成首刷，此处兜底）。 */
export function initTheme(): void {
  let saved: string | null = null;
  try {
    saved = localStorage.getItem(STORAGE_KEY);
  } catch {
    /* ignore */
  }
  document.documentElement.setAttribute("data-theme", saved === "light" ? "light" : "dark");
}
