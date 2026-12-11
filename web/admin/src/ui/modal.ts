/**
 * 弹窗（Modal）与危险操作二次确认（1:1 移植自设计稿 assets/js/ui.js）。
 */
import { iconSVG } from "@/icons";
import { esc } from "@/utils/format";

/** ModalAction 描述弹窗底部按钮。 */
export interface ModalAction {
  text: string;
  type?: string;
  icon?: string;
  onClick?: (close: () => void) => void;
}

/** ModalOpts 描述 openModal 入参。 */
export interface ModalOpts {
  title: string;
  icon?: string;
  iconType?: "brand" | "danger" | "warn";
  body: string;
  wide?: boolean;
  maskClose?: boolean;
  actions?: ModalAction[];
}

/** openModal 打开一个模态弹窗，返回关闭函数。 */
export function openModal(opts: ModalOpts): () => void {
  const root = document.getElementById("modal-root");
  if (!root) return () => {};
  const mask = document.createElement("div");
  mask.className = "modal-mask";
  const iconHTML = opts.icon
    ? `<span class="m-icon ${opts.iconType || "brand"}">${iconSVG(opts.icon, 20)}</span>`
    : "";
  mask.innerHTML =
    `<div class="modal${opts.wide ? " wide" : ""}">` +
    `<div class="modal-head">${iconHTML}<h3>${esc(opts.title)}</h3>` +
    `<button class="icon-btn" data-close>${iconSVG("close", 17)}</button></div>` +
    `<div class="modal-body">${opts.body}</div>` +
    (opts.actions ? '<div class="modal-foot"></div>' : "") +
    "</div>";
  root.appendChild(mask);
  const foot = mask.querySelector(".modal-foot");
  (opts.actions || []).forEach((a) => {
    const b = document.createElement("button");
    b.className = "btn " + (a.type || "btn-ghost");
    b.innerHTML = (a.icon ? iconSVG(a.icon, 15) : "") + esc(a.text);
    b.onclick = () => {
      if (a.onClick) a.onClick(close);
    };
    if (foot) foot.appendChild(b);
  });
  function close() {
    mask.style.animation = "fade-in .18s reverse forwards";
    setTimeout(() => mask.remove(), 150);
  }
  const closeBtn = mask.querySelector("[data-close]") as HTMLButtonElement | null;
  if (closeBtn) closeBtn.onclick = close;
  mask.addEventListener("mousedown", (e) => {
    if (e.target === mask && opts.maskClose !== false) close();
  });
  return close;
}

/** ConfirmOpts 描述 confirmModal 入参。 */
export interface ConfirmOpts {
  title?: string;
  icon?: string;
  danger?: boolean;
  desc: string;
  okText?: string;
  onOk?: () => void;
}

/** confirmModal 危险操作二次确认弹窗。 */
export function confirmModal(opts: ConfirmOpts): () => void {
  return openModal({
    title: opts.title || "确认操作",
    icon: opts.icon || "alert",
    iconType: opts.danger === false ? "warn" : "danger",
    body: '<p class="m-desc">' + opts.desc + "</p>",
    actions: [
      { text: "取消", onClick: (close) => close() },
      {
        text: opts.okText || "确认执行",
        type: opts.danger === false ? "btn-primary" : "btn-danger",
        onClick: (close) => {
          close();
          if (opts.onOk) opts.onOk();
        },
      },
    ],
  });
}
