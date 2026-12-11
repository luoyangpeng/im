/**
 * 右侧抽屉（Drawer，1:1 移植自设计稿 assets/js/ui.js）。
 */
import { iconSVG } from "@/icons";
import { esc } from "@/utils/format";

/** DrawerOpts 描述 openDrawer 入参。 */
export interface DrawerOpts {
  title: string;
  sub?: string;
  body: string;
  wide?: boolean;
  foot?: string;
  onMount?: (wrap: HTMLElement, close: () => void) => void;
}

/** openDrawer 打开一个右侧抽屉，返回关闭函数。 */
export function openDrawer(opts: DrawerOpts): () => void {
  const root = document.getElementById("drawer-root");
  if (!root) return () => {};
  const wrap = document.createElement("div");
  wrap.innerHTML =
    '<div class="drawer-mask"></div>' +
    `<div class="drawer${opts.wide ? " wide" : ""}">` +
    '<div class="drawer-head">' +
    `<div><h3>${esc(opts.title)}</h3>${opts.sub ? `<div class="dh-sub">${opts.sub}</div>` : ""}</div>` +
    `<button class="icon-btn" data-close>${iconSVG("close", 17)}</button>` +
    "</div>" +
    `<div class="drawer-body">${opts.body}</div>` +
    (opts.foot ? `<div class="drawer-foot">${opts.foot}</div>` : "") +
    "</div>";
  root.appendChild(wrap);
  const drawer = wrap.querySelector(".drawer") as HTMLElement;
  const mask = wrap.querySelector(".drawer-mask") as HTMLElement;
  function close() {
    drawer.classList.add("closing");
    mask.style.animation = "fade-in .2s reverse forwards";
    setTimeout(() => wrap.remove(), 210);
  }
  const closeBtn = wrap.querySelector("[data-close]") as HTMLButtonElement | null;
  if (closeBtn) closeBtn.onclick = close;
  mask.addEventListener("mousedown", close);
  if (opts.onMount) opts.onMount(wrap, close);
  return close;
}
