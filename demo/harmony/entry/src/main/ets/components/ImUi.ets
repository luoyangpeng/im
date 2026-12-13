// ImUi：对标腾讯云 IM 移动端 Demo 的配色与头像占位组件。

/** 主题主色（TUIKit 经典蓝）。 */
export const IM_PRIMARY: string = '#1C66E5';

/** 己方气泡底色。 */
export const IM_BUBBLE_SELF: string = '#95EC69';

/** 聊天区背景。 */
export const IM_BG_CHAT: string = '#F0F2F5';

/** 列表/输入区浅灰背景。 */
export const IM_BG_FUNCTION: string = '#F3F4F6';

/** 主文字色（约 90% 黑）。 */
export const IM_TEXT_PRIMARY: string = '#000000E6';

/** 次级文字色。 */
export const IM_TEXT_SECONDARY: string = '#00000099';

/** 弱化文字色。 */
export const IM_TEXT_TERTIARY: string = '#00000066';

/** 危险/未读角标色。 */
export const IM_DANGER: string = '#E54545';

/** 成功色（接听等）。 */
export const IM_SUCCESS: string = '#2BA471';

const AVATAR_PALETTE: string[] = [
  '#1C66E5',
  '#07C160',
  '#FF8F1F',
  '#FA5151',
  '#8A64E5',
  '#00B8A9',
  '#ED7B2F',
  '#2B87DB',
];

/** avatarColor 按用户 ID 哈希生成稳定头像底色。 */
export function avatarColor(userId: string): string {
  if (userId.length === 0) {
    return AVATAR_PALETTE[0];
  }
  let hash = 0;
  for (let i = 0; i < userId.length; i++) {
    hash = (hash * 31 + userId.charCodeAt(i)) >>> 0;
  }
  return AVATAR_PALETTE[hash % AVATAR_PALETTE.length];
}

/** imAvatar 圆角方形首字母头像（按 id 哈希上色）。 */
@Builder
export function imAvatar(userId: string, initial: string, size: number, round: boolean = false) {
  Column() {
    Text(initial)
      .fontColor(Color.White)
      .fontSize(size * 0.4)
      .fontWeight(FontWeight.Medium)
  }
  .width(size)
  .height(size)
  .justifyContent(FlexAlign.Center)
  .backgroundColor(avatarColor(userId))
  .borderRadius(round ? size / 2 : Math.max(6, Math.floor(size * 0.14)))
}

/** iconSquareBtn 列表顶栏方形图标按钮（搜索旁 + 等）。 */
@Builder
export function iconSquareBtn(label: string, onTap: () => void) {
  Button({ type: ButtonType.Normal }) {
    Text(label)
      .fontSize(18)
      .fontColor(IM_TEXT_PRIMARY)
  }
  .width(36)
  .height(36)
  .padding(0)
  .backgroundColor(IM_BG_FUNCTION)
  .borderRadius(6)
  .onClick(onTap)
}

/** unreadBadge 会话/申请未读角标。 */
@Builder
export function unreadBadge(count: number, muted: boolean = false) {
  if (count > 0) {
    Text(count > 99 ? '99+' : `${count}`)
      .fontSize(11)
      .fontColor(Color.White)
      .padding({ left: 5, right: 5 })
      .constraintSize({ minHeight: 18, minWidth: 18 })
      .textAlign(TextAlign.Center)
      .backgroundColor(muted ? '#C0C4CC' : IM_DANGER)
      .borderRadius(9)
  }
}