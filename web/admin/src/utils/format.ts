/**
 * 格式化与展示辅助函数（1:1 移植自设计稿 assets/js/ui.js）。
 */

/** fmtNum 以千分位格式化数字。 */
export function fmtNum(n: number | null | undefined): string {
  if (n == null || isNaN(n)) return "-";
  return Number(n).toLocaleString("zh-CN");
}

/** fmtWan 以「万/亿」缩写大数字。 */
export function fmtWan(n: number): string {
  if (n >= 100000000) return (n / 100000000).toFixed(2) + " 亿";
  if (n >= 10000) return (n / 10000).toFixed(1) + " 万";
  return fmtNum(n);
}

/** pad2 两位补零。 */
export function pad2(n: number): string {
  return n < 10 ? "0" + n : "" + n;
}

/** toTime 将后端时间（RFC3339 字符串或毫秒时间戳）转换为毫秒时间戳。 */
export function toTime(ts: string | number | null | undefined): number {
  if (ts == null || ts === "") return 0;
  if (typeof ts === "number") return ts;
  const t = Date.parse(ts);
  return isNaN(t) ? 0 : t;
}

/** fmtTime 格式化为 YYYY-MM-DD HH:mm（withSec 时带秒）。 */
export function fmtTime(ts: string | number | null | undefined, withSec = false): string {
  const ms = toTime(ts);
  if (!ms) return "-";
  const d = new Date(ms);
  const s = `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
  return withSec ? `${s}:${pad2(d.getSeconds())}` : s;
}

/** fmtDate 格式化为 YYYY-MM-DD。 */
export function fmtDate(ts: string | number | null | undefined): string {
  const ms = toTime(ts);
  if (!ms) return "-";
  const d = new Date(ms);
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

/** timeAgo 相对时间（刚刚 / n 分钟前 / n 小时前 / n 天前）。 */
export function timeAgo(ts: string | number | null | undefined): string {
  const ms = toTime(ts);
  if (!ms) return "-";
  const diff = Date.now() - ms;
  if (diff < 60000) return "刚刚";
  if (diff < 3600000) return Math.floor(diff / 60000) + " 分钟前";
  if (diff < 86400000) return Math.floor(diff / 3600000) + " 小时前";
  if (diff < 7 * 86400000) return Math.floor(diff / 86400000) + " 天前";
  return fmtDate(ms);
}

/** fmtDur 格式化秒数为时长（12″ / 3′05″ / 1时02′）。 */
export function fmtDur(sec: number): string {
  if (sec < 60) return sec + "″";
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  if (m < 60) return m + "′" + pad2(s) + "″";
  return Math.floor(m / 60) + "时" + pad2(m % 60) + "′";
}

/** esc 转义 HTML 特殊字符，防注入。 */
export function esc(s: unknown): string {
  if (s == null) return "";
  return String(s).replace(/[&<>"']/g, (c) => {
    switch (c) {
      case "&":
        return "&amp;";
      case "<":
        return "&lt;";
      case ">":
        return "&gt;";
      case '"':
        return "&quot;";
      default:
        return "&#39;";
    }
  });
}

/** avatarClass 按种子字符串稳定选择头像渐变色类（av-0 ~ av-7）。 */
export function avatarClass(seed: string): string {
  let h = 0;
  const str = seed || "x";
  for (let i = 0; i < str.length; i++) h = (h * 31 + str.charCodeAt(i)) % 997;
  return "av-" + (h % 8);
}

/** avatarLetter 取头像首字符。 */
export function avatarLetter(name: string): string {
  return (name || "?").slice(0, 1);
}
