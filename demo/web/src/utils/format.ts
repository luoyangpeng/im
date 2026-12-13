import { C2CMessage, ConversationItem, MsgType } from "@im/ts-core";

// formatTime 将会话时间格式化为「今天 HH:mm / 昨天 / MM-DD / YYYY-MM-DD」。
export function formatTime(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const now = new Date();
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const pad = (n: number) => String(n).padStart(2, "0");
  if (d.getTime() >= startOfToday) {
    return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
  if (d.getTime() >= startOfToday - 24 * 3600 * 1000) {
    return "昨天";
  }
  if (d.getFullYear() === now.getFullYear()) {
    return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  }
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// formatMsgTime 为聊天页消息时间戳格式（HH:mm）。
export function formatMsgTime(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// msgPreview 生成会话列表的最后一条消息摘要。
export function msgPreview(conv: ConversationItem): string {
  const s = conv.last_msg_summary;
  if (!s) return "";
  if (s.status === "revoked") return "[消息已撤回]";
  switch (s.msg_type) {
    case MsgType.Text:
      return s.text || "[文本]";
    case MsgType.Image:
      return "[图片]";
    case MsgType.Sound:
      return "[语音]";
    case MsgType.Video:
      return "[视频]";
    case MsgType.File:
      return "[文件]";
    case MsgType.Location:
      return "[位置]";
    case MsgType.Face:
      return "[表情]";
    default:
      return "[自定义消息]";
  }
}

// msgText 提取文本消息正文。
export function msgText(msg: C2CMessage): string {
  const t = msg.content?.text;
  return typeof t === "string" ? t : "";
}

// formatDuration 将毫秒时长格式化为 mm:ss 或 hh:mm:ss（通话计时）。
export function formatDuration(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${pad(h)}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
}

// initialOf 取用户 ID 首字符作为头像占位字母。
export function initialOf(id: string): string {
  return (id || "?").replace(/^u_/, "").charAt(0).toUpperCase() || "?";
}

// avatarColor 按标识哈希生成稳定头像底色（对齐腾讯 IM Demo 多彩头像）。
const AVATAR_PALETTE = [
  "#1c66e5",
  "#07c160",
  "#ff8f1f",
  "#fa5151",
  "#8a64e5",
  "#00b8a9",
  "#ed7b2f",
  "#2b87db",
];

export function avatarColor(id: string): string {
  if (!id) return AVATAR_PALETTE[0];
  let hash = 0;
  for (let i = 0; i < id.length; i++) {
    hash = (hash * 31 + id.charCodeAt(i)) >>> 0;
  }
  return AVATAR_PALETTE[hash % AVATAR_PALETTE.length];
}
