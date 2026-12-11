import { router } from '@kit.ArkUI';
import { photoAccessHelper } from '@kit.MediaLibraryKit';
import { fileIo } from '@kit.CoreFileKit';
import { ChatMsg, IMStore, formatTime, initialOf } from '../viewmodel/IMStore';
import { avatar } from './MainPage';

// 聊天页：漫游加载、文本/图片发送、长按撤回、已读回执、音视频呼叫入口。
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
      // 顶部导航栏：返回、对端 ID、音视频呼叫
      Row() {
        Text('‹ 返回')
          .fontSize(15)
          .fontColor('#1F6FEB')
          .onClick(() => {
            router.back();
          })
        Text(this.peer)
          .fontSize(17)
          .fontWeight(FontWeight.Medium)
          .layoutWeight(1)
          .textAlign(TextAlign.Center)
          .maxLines(1)
          .textOverflow({ overflow: TextOverflow.Ellipsis })
        Text('📞')
          .fontSize(20)
          .padding({ left: 10, right: 10 })
          .onClick(() => {
            this.store.startCall(this.peer, 'audio');
            router.pushUrl({ url: 'pages/CallPage' });
          })
        Text('📹')
          .fontSize(20)
          .padding({ left: 4, right: 4 })
          .onClick(() => {
            this.store.startCall(this.peer, 'video');
            router.pushUrl({ url: 'pages/CallPage' });
          })
      }
      .width('100%')
      .padding({ left: 12, right: 12, top: 10, bottom: 10 })
      .backgroundColor('#FFFFFF')

      // 消息列表
      List({ scroller: this.scroller, space: 10 }) {
        if (this.store.roamDone.get(this.peer) !== true) {
          ListItem() {
            Text('加载更多历史消息')
              .fontSize(12)
              .fontColor('#1F6FEB')
              .padding(8)
              .onClick(() => {
                const first = this.store.messagesOf(this.peer)[0];
                this.store.loadRoam(this.peer, first !== undefined ? first.seq : 0);
              })
          }
          .width('100%')
        }
        ForEach(this.store.messagesOf(this.peer), (msg: ChatMsg) => {
          ListItem() {
            this.messageRow(msg)
          }
        }, (msg: ChatMsg) => msg.id)
      }
      .layoutWeight(1)
      .width('100%')
      .padding({ left: 12, right: 12, top: 10 })

      // 输入区：相册选图 + 文本发送
      Row({ space: 8 }) {
        Text('🖼')
          .fontSize(22)
          .padding(6)
          .onClick(() => {
            this.pickAndSendImage();
          })
        TextInput({ text: this.draft, placeholder: '输入消息' })
          .layoutWeight(1)
          .height(40)
          .onChange((v: string) => {
            this.draft = v;
          })
          .onSubmit(() => {
            this.sendDraft();
          })
        Button('发送')
          .height(40)
          .enabled(this.draft.trim().length > 0)
          .onClick(() => {
            this.sendDraft();
          })
      }
      .width('100%')
      .padding(10)
      .backgroundColor('#FFFFFF')
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#F3F5F7')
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
    }, 100);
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
        } finally {
          fileIo.closeSync(file);
        }
      })
      .catch((err: Error) => {
        console.error(`[IMDemo] pick image failed: ${err.message}`);
      });
  }

  // readLabel 仅最后一条己方消息展示已读/未读回执。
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
        avatar(initialOf(msg.fromID), 34)
      }

      Column({ space: 4 }) {
        if (msg.status === 'revoked') {
          Text('消息已撤回')
            .fontSize(12)
            .fontColor('#8A94A6')
            .padding({ left: 10, right: 10, top: 6, bottom: 6 })
            .backgroundColor('#EDEFF2')
            .borderRadius(8)
        } else if (msg.msgType === 2 && msg.url.length > 0) {
          Image(msg.url)
            .width(220)
            .objectFit(ImageFit.Contain)
            .borderRadius(8)
            .objectRepeat(ImageRepeat.NoRepeat)
        } else {
          Text(msg.text)
            .fontSize(15)
            .padding({ left: 12, right: 12, top: 8, bottom: 8 })
            .backgroundColor(msg.fromID === this.store.userId ? '#95EC69' : '#FFFFFF')
            .borderRadius(8)
        }

        Row({ space: 6 }) {
          Text(formatTime(msg.createdAt))
            .fontSize(10)
            .fontColor('#9AA1AC')
          if (this.readLabelOf(msg).length > 0) {
            Text(this.readLabelOf(msg))
              .fontSize(10)
              .fontColor('#9AA1AC')
          }
        }
      }
      .alignItems(msg.fromID === this.store.userId ? HorizontalAlign.End : HorizontalAlign.Start)
      .bindContextMenu(this.contextMenuFor(msg), ResponseType.LongPress)

      if (msg.fromID === this.store.userId) {
        avatar(initialOf(msg.fromID), 34)
      } else {
        Blank()
      }
    }
    .width('100%')
  }

  // contextMenuFor 仅己方未撤回消息长按展示「撤回」。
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
