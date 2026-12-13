import { router } from '@kit.ArkUI';
import { photoAccessHelper } from '@kit.MediaLibraryKit';
import { fileIo } from '@kit.CoreFileKit';
import { ChatMsg, IMStore, formatMsgTime, formatTime, initialOf } from '../viewmodel/IMStore';
import {
  IM_BG_CHAT,
  IM_BUBBLE_SELF,
  IM_PRIMARY,
  IM_TEXT_PRIMARY,
  IM_TEXT_TERTIARY,
  imAvatar
} from '../components/ImUi';

// 聊天页：漫游、文本/图片发送、长按撤回、已读回执与音视频呼叫（TUIKit 移动端风格）。
@Entry
@Component
struct ChatPage {
  @State store: IMStore = IMStore.instance();
  @State peer: string = '';
  @State draft: string = '';
  private scroller: Scroller = new Scroller();

  aboutToAppear(): void {
    const params = router.getParams() as Record<string, Object>;
    this.peer = (params['peer'] as string) ?? '';
    this.store.activePeer = this.peer;
    if (this.store.messagesOf(this.peer).length === 0) {
      this.store.loadRoam(this.peer);
    }
    this.store.markRead(this.peer);
  }

  aboutToDisappear(): void {
    this.store.activePeer = '';
  }

  build() {
    Column() {
      this.chatHeader()

      List({ scroller: this.scroller, space: 0 }) {
        if (this.store.roamDone.get(this.peer) !== true) {
          ListItem() {
            Text('加载更多历史消息')
              .fontSize(12)
              .fontColor(IM_PRIMARY)
              .padding(10)
              .width('100%')
              .textAlign(TextAlign.Center)
              .onClick(() => {
                const first = this.store.messagesOf(this.peer)[0];
                this.store.loadRoam(this.peer, first !== undefined ? first.seq : 0);
              })
          }
        }

        ForEach(this.store.messagesOf(this.peer), (msg: ChatMsg, idx: number) => {
          ListItem() {
            Column() {
              if (this.showTimeDivider(idx)) {
                this.timeDivider(msg.createdAt)
              }
              this.messageRow(msg)
            }
            .width('100%')
          }
        }, (msg: ChatMsg) => msg.id)
      }
      .layoutWeight(1)
      .width('100%')
      .padding({ left: 12, right: 12, top: 8, bottom: 8 })
      .backgroundColor(IM_BG_CHAT)

      this.inputPanel()
    }
    .width('100%')
    .height('100%')
    .backgroundColor(IM_BG_CHAT)
  }

  @Builder
  chatHeader() {
    Row() {
      Text('‹')
        .fontSize(26)
        .fontColor(IM_PRIMARY)
        .width(36)
        .onClick(() => {
          router.back();
        })
      Text(this.peer)
        .fontSize(16)
        .fontWeight(FontWeight.Medium)
        .fontColor(IM_TEXT_PRIMARY)
        .layoutWeight(1)
        .textAlign(TextAlign.Center)
        .maxLines(1)
        .textOverflow({ overflow: TextOverflow.Ellipsis })

      Row({ space: 4 }) {
        Text('📞')
          .fontSize(20)
          .padding(8)
          .onClick(() => {
            this.store.startCall(this.peer, 'audio');
            router.pushUrl({ url: 'pages/CallPage' });
          })
        Text('📹')
          .fontSize(20)
          .padding(8)
          .onClick(() => {
            this.store.startCall(this.peer, 'video');
            router.pushUrl({ url: 'pages/CallPage' });
          })
      }
      .width(72)
      .justifyContent(FlexAlign.End)
    }
    .width('100%')
    .height(52)
    .padding({ left: 8, right: 4 })
    .backgroundColor('#FFFFFF')
    .border({ width: { bottom: 0.5 }, color: 'rgba(0,0,0,0.08)' })
  }

  @Builder
  inputPanel() {
    Column() {
      Row({ space: 2 }) {
        Text('🖼')
          .fontSize(22)
          .padding(8)
          .onClick(() => {
            this.pickAndSendImage();
          })
        Text('📞')
          .fontSize(22)
          .padding(8)
          .onClick(() => {
            this.store.startCall(this.peer, 'audio');
            router.pushUrl({ url: 'pages/CallPage' });
          })
        Text('📹')
          .fontSize(22)
          .padding(8)
          .onClick(() => {
            this.store.startCall(this.peer, 'video');
            router.pushUrl({ url: 'pages/CallPage' });
          })
      }
      .width('100%')

      Row({ space: 8 }) {
        TextArea({ text: this.draft, placeholder: '输入消息' })
          .layoutWeight(1)
          .height(72)
          .backgroundColor(Color.Transparent)
          .borderRadius(0)
          .onChange((v: string) => {
            this.draft = v;
          })
        Button('发送')
          .height(36)
          .fontSize(14)
          .padding({ left: 14, right: 14 })
          .backgroundColor(IM_PRIMARY)
          .enabled(this.draft.trim().length > 0)
          .onClick(() => {
            this.sendDraft();
          })
      }
      .width('100%')
      .alignItems(VerticalAlign.Bottom)
    }
    .width('100%')
    .padding({ left: 6, right: 12, top: 4, bottom: 10 })
    .backgroundColor('#FFFFFF')
    .border({ width: { top: 0.5 }, color: 'rgba(0,0,0,0.08)' })
  }

  private sendDraft(): void {
    const text = this.draft.trim();
    if (text.length === 0) {
      return;
    }
    this.store.sendText(this.peer, text);
    this.draft = '';
    setTimeout(() => {
      this.scroller.scrollEdge(Edge.Bottom);
    }, 80);
  }

  private pickAndSendImage(): void {
    const picker = new photoAccessHelper.PhotoViewPicker();
    const options = new photoAccessHelper.PhotoSelectOptions();
    options.MIMEType = photoAccessHelper.PhotoViewMIMETYPE.IMAGE_TYPE;
    options.maxSelectNumber = 1;
    picker.select(options)
      .then((result: photoAccessHelper.PhotoSelectResult) => {
        if (result.photoUris.length === 0) {
          return;
        }
        const uri = result.photoUris[0];
        const file = fileIo.openSync(uri, fileIo.OpenMode.READ_ONLY);
        try {
          const stat = fileIo.statSync(file.fd);
          const buf = new ArrayBuffer(stat.size);
          fileIo.readSync(file.fd, buf);
          this.store.sendImage(this.peer, buf, 'image/jpeg');
          setTimeout(() => {
            this.scroller.scrollEdge(Edge.Bottom);
          }, 200);
        } finally {
          fileIo.closeSync(file);
        }
      })
      .catch((err: Error) => {
        console.error(`[IMDemo] pick image failed: ${err.message}`);
      });
  }

  private showTimeDivider(idx: number): boolean {
    const list = this.store.messagesOf(this.peer);
    if (idx === 0) {
      return true;
    }
    const cur = list[idx];
    const prev = list[idx - 1];
    if (cur === undefined || prev === undefined) {
      return false;
    }
    return this.msgGapMs(cur, prev) > 5 * 60 * 1000;
  }

  private msgGapMs(a: ChatMsg, b: ChatMsg): number {
    const ta = this.parseIsoMs(a.createdAt);
    const tb = this.parseIsoMs(b.createdAt);
    if (ta < 0 || tb < 0) {
      return 0;
    }
    return Math.abs(ta - tb);
  }

  private parseIsoMs(iso: string): number {
    if (iso.length === 0) {
      return -1;
    }
    let s = iso.replace(' ', 'T');
    if (!s.endsWith('Z') && !s.includes('+')) {
      s += 'Z';
    }
    s = s.replace(/\.(\d{3})\d+/, '.$1');
    const t = Date.parse(s);
    return Number.isNaN(t) ? -1 : t;
  }

  @Builder
  timeDivider(iso: string) {
    Row() {
      Text(this.formatDividerText(iso))
        .fontSize(12)
        .fontColor(IM_TEXT_TERTIARY)
        .padding({ left: 10, right: 10, top: 2, bottom: 2 })
        .backgroundColor('rgba(0,0,0,0.05)')
        .borderRadius(10)
    }
    .width('100%')
    .justifyContent(FlexAlign.Center)
    .margin({ top: 8, bottom: 8 })
  }

  private formatDividerText(iso: string): string {
    const datePart = formatTime(iso);
    if (datePart.includes(':')) {
      return datePart;
    }
    const hm = formatMsgTime(iso);
    return hm.length > 0 ? `${datePart} ${hm}` : datePart;
  }

  private readLabelOf(msg: ChatMsg): string {
    const list = this.store.messagesOf(this.peer);
    const lastSelf = [...list].reverse().find((m: ChatMsg) => m.fromID === this.store.userId && m.status !== 'revoked');
    if (lastSelf === undefined || lastSelf.id !== msg.id) {
      return '';
    }
    const readSeq = this.store.peerReadSeq.get(this.peer) ?? 0;
    return msg.seq <= readSeq ? '已读' : '未读';
  }

  @Builder
  messageRow(msg: ChatMsg) {
    Row({ space: 8 }) {
      if (msg.fromID === this.store.userId) {
        Blank()
      } else {
        imAvatar(msg.fromID, initialOf(msg.fromID), 36)
      }

      Column({ space: 4 }) {
        if (msg.status === 'revoked') {
          Text('消息已撤回')
            .fontSize(12)
            .fontColor(IM_TEXT_TERTIARY)
            .fontStyle(FontStyle.Italic)
            .padding({ left: 10, right: 10, top: 6, bottom: 6 })
            .backgroundColor('rgba(0,0,0,0.04)')
            .borderRadius(6)
        } else if (msg.msgType === 2 && msg.url.length > 0) {
          Image(msg.url)
            .width(220)
            .constraintSize({ maxHeight: 240 })
            .objectFit(ImageFit.Cover)
            .borderRadius(4)
            .backgroundColor('#FFFFFF')
            .padding(4)
        } else {
          Text(msg.text)
            .fontSize(14)
            .lineHeight(22)
            .padding({ left: 12, right: 12, top: 9, bottom: 9 })
            .backgroundColor(msg.fromID === this.store.userId ? IM_BUBBLE_SELF : '#FFFFFF')
            .borderRadius(6)
        }

        if (this.readLabelOf(msg).length > 0) {
          Text(this.readLabelOf(msg))
            .fontSize(11)
            .fontColor(IM_TEXT_TERTIARY)
        }
      }
      .alignItems(msg.fromID === this.store.userId ? HorizontalAlign.End : HorizontalAlign.Start)
      .constraintSize({ maxWidth: '72%' })
      .bindContextMenu(this.contextMenuFor(msg), ResponseType.LongPress)

      if (msg.fromID === this.store.userId) {
        imAvatar(msg.fromID, initialOf(msg.fromID), 36)
      } else {
        Blank()
      }
    }
    .width('100%')
    .margin({ bottom: 14 })
    .alignItems(VerticalAlign.Top)
  }

  @Builder
  contextMenuFor(msg: ChatMsg) {
    Menu() {
      if (msg.fromID === this.store.userId && msg.status !== 'revoked') {
        MenuItem({ content: '撤回' })
          .onClick(() => {
            this.store.revoke(msg.id);
          })
      }
    }
  }
}