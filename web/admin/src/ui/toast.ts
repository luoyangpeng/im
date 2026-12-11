/**
 * 全局 Toast 通知（1:1 移植自设计稿 assets/js/ui.js）。
 */
import { iconSVG } from "@/icons";
import { esc } from "@/utils/format";

export type ToastType = "success" | "error" | "info" | "warn";

const TOAST_ICONS: Record<ToastType, string> = {
  success: "checkCircle",
  error: "alert",
  info: "info",
  warn: "alert",
};

/** toast 在页面顶部弹出一条轻提示，2.6s 后自动消失。 */
export function toast(msg: string, type: ToastType = "success"): void {
  const root = document.getElementById("toast-root");
  if (!root) return;
  const el = document.createElement("div");
  el.className = "toast " + type;
  el.innerHTML = iconSVG(TOAST_ICONS[type] || "info", 16) + "<span>" + esc(msg) + "</span>";
  root.appendChild(el);
  setTimeout(() => {
    el.classList.add("out");
    setTimeout(() => el.remove(), 260);
  }, 2600);
}
