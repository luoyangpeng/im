/**
 * HTML 字符串构建助手（1:1 移植自设计稿 assets/js/ui.js），
 * 用于抽屉/弹窗等命令式 DOM 的 body 内容拼接；页面模板请优先使用 Vue 绑定。
 */
import { esc } from "@/utils/format";

/** AvatarOpts 描述头像渲染选项。 */
export interface AvatarOpts {
  seed?: string;
  size?: string;
  online?: boolean;
}

/** avatarHTML 生成渐变首字符头像（av-0~7 稳定配色，可选在线点）。 */
export function avatarHTML(name: string, opts: AvatarOpts = {}): string {
  let seed = 0;
  const str = (opts.seed || name || "x") + "";
  for (let i = 0; i < str.length; i++) seed = (seed * 31 + str.charCodeAt(i)) % 997;
  const cls = "av-" + (seed % 8);
  const ch = esc((name || "?").slice(0, 1));
  const presence =
    opts.online === true
      ? '<span class="presence online"></span>'
      : opts.online === false
        ? '<span class="presence offline"></span>'
        : "";
  return `<span class="avatar ${cls}${opts.size ? " " + opts.size : ""}" title="${esc(name)}">${ch}${presence}</span>`;
}

/** badge 生成状态徽章。 */
export function badge(type: string, text: string, noDot = false): string {
  return `<span class="badge badge-${type}${noDot ? " no-dot" : ""}">${esc(text)}</span>`;
}

/** UserCellView 为用户单元格数据。 */
export interface UserCellView {
  user_id: string;
  nickname?: string;
  online?: boolean;
}

/** userCell 生成「头像 + 昵称 + ID」单元格。 */
export function userCell(u: UserCellView, withPresence = false): string {
  return (
    '<div class="user-cell">' +
    avatarHTML(u.nickname || u.user_id, {
      seed: u.user_id,
      online: withPresence ? u.online : undefined,
    }) +
    `<div class="uc-meta"><div class="uc-name">${esc(u.nickname || "-")}</div>` +
    `<div class="uc-id">${esc(u.user_id)}</div></div></div>`
  );
}

/** emptyHTML 生成空状态。 */
export function emptyHTML(text: string, sub?: string): string {
  return (
    `<div class="empty">${searchIcon()}<b>${esc(text || "暂无数据")}</b>` +
    (sub ? `<i>${esc(sub)}</i>` : "") +
    "</div>"
  );
}

function searchIcon(): string {
  return `<svg viewBox="0 0 24 24" width="52" height="52" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.8-3.8"/></svg>`;
}

/** descGrid 生成描述网格（pairs 的 value 允许 HTML）。 */
export function descGrid(pairs: [string, string][]): string {
  return (
    '<div class="desc-grid">' +
    pairs
      .map(
        (p) =>
          `<div class="dg-item"><div class="dg-label">${esc(p[0])}</div><div class="dg-value">${p[1]}</div></div>`,
      )
      .join("") +
    "</div>"
  );
}
