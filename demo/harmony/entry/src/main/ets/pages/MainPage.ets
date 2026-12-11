import { router } from '@kit.ArkUI';
import { AppItem, ConvItem, FriendItem, IMStore, formatTime, initialOf, msgPreview } from '../viewmodel/IMStore';

// 主界面：底部双 Tab（会话 / 通讯录，含未读与申请角标）。
@Entry
@Component
struct MainPage {
  @State store: IMStore = IMStore.instance();
  @State tab: number = 0;

  build() {
    Tabs({ barPosition: BarPosition.End, index: this.tab }) {
      TabContent() {
        ConversationTab()
      }
      .tabBar(this.tabBar('会话', this.store.unreadTotal))

      TabContent() {
        ContactTab()
      }
      .tabBar(this.tabBar('通讯录', this.store.applications.length))
    }
    .barHeight(56)
    .onChange((index: number) => {
      this.tab = index;
    })
  }

  @Builder
  tabBar(title: string, count: number) {
    Badge({ count, maxCount: 99 }) {
      Text(title)
        .fontSize(16)
        .padding({ left: 8, right: 8, top: 6, bottom: 6 })
    }
  }
}

// 会话列表页：顶部输入 UserID 发起会话，列表实时刷新未读角标，右上角退出登录。
@Component
struct ConversationTab {
  @State store: IMStore = IMStore.instance();
  @State newPeer: string = '';

  build() {
    Column() {
      Row() {
        Text('会话')
          .fontSize(20)
          .fontWeight(FontWeight.Bold)
          .layoutWeight(1)
        Text(this.store.userId)
          .fontSize(12)
          .fontColor('#8A94A6')
        Button('退出')
          .fontSize(13)
          .height(28)
          .margin({ left: 8 })
          .backgroundColor('#F0F2F5')
          .fontColor('#D54941')
          .onClick(() => {
            this.store.logout();
          })
      }
      .width('100%')
      .padding({ left: 16, right: 16, top: 12, bottom: 8 })

      Row({ space: 8 }) {
        TextInput({ text: this.newPeer, placeholder: '输入对方 UserID 发起会话，如 u_b' })
          .layoutWeight(1)
          .height(40)
          .onChange((v: string) => {
            this.newPeer = v;
          })
        Button('发起')
          .height(40)
          .enabled(this.newPeer.trim().length > 0)
          .onClick(() => {
            const peer = this.newPeer.trim();
            if (peer.length === 0 || peer === this.store.userId) {
              return;
            }
            this.newPeer = '';
            router.pushUrl({ url: 'pages/ChatPage', params: { peer } });
          })
      }
      .width('100%')
      .padding({ left: 16, right: 16, bottom: 8 })

      if (this.store.conversations.length === 0) {
        Column() {
          Text('暂无会话，输入 UserID 发起第一个会话吧')
            .fontSize(13)
            .fontColor('#8A94A6')
        }
        .layoutWeight(1)
        .justifyContent(FlexAlign.Center)
      } else {
        List() {
          ForEach(this.store.conversations, (conv: ConvItem) => {
            ListItem() {
              this.convRow(conv)
            }
          }, (conv: ConvItem) => conv.id)
        }
        .layoutWeight(1)
        .divider({ strokeWidth: 0.5, color: '#E5E7EB', startMargin: 76 })
      }
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#FFFFFF')
  }

  @Builder
  convRow(conv: ConvItem) {
    Row({ space: 12 }) {
      avatar(initialOf(conv.peerID), 44)
      Column({ space: 4 }) {
        Row() {
          Text(conv.peerID)
            .fontSize(16)
            .layoutWeight(1)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
          Text(formatTime(conv.timeText))
            .fontSize(12)
            .fontColor('#8A94A6')
        }
        .width('100%')

        Row() {
          Text((conv.pinned ? '[置顶] ' : '') + conv.preview)
            .fontSize(13)
            .fontColor('#8A94A6')
            .layoutWeight(1)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
          if (conv.unread > 0) {
            Text(conv.unread > 99 ? '99+' : `${conv.unread}`)
              .fontSize(10)
              .fontColor(Color.White)
              .padding({ left: 6, right: 6, top: 1, bottom: 1 })
              .backgroundColor('#D54941')
              .borderRadius(8)
          }
        }
        .width('100%')
      }
      .layoutWeight(1)
    }
    .width('100%')
    .padding({ left: 16, right: 16, top: 10, bottom: 10 })
    .onClick(() => {
      router.pushUrl({ url: 'pages/ChatPage', params: { peer: conv.peerID } });
    })
  }
}

// 通讯录页：添加好友、申请列表同意/拒绝、好友列表发起单聊/删除。
@Component
struct ContactTab {
  @State store: IMStore = IMStore.instance();
  @State toUserID: string = '';
  @State message: string = '';

  build() {
    Column() {
      Row() {
        Text('通讯录')
          .fontSize(20)
          .fontWeight(FontWeight.Bold)
          .layoutWeight(1)
      }
      .width('100%')
      .padding({ left: 16, right: 16, top: 12, bottom: 8 })

      List({ space: 12 }) {
        ListItem() {
          Column({ space: 8 }) {
            Text('添加好友')
              .fontSize(15)
              .fontWeight(FontWeight.Medium)
            TextInput({ text: this.toUserID, placeholder: '对方 UserID，如 u_b' })
              .height(40)
              .onChange((v: string) => {
                this.toUserID = v;
              })
            TextInput({ text: this.message, placeholder: '验证信息（可选）' })
              .height(40)
              .onChange((v: string) => {
                this.message = v;
              })
            Button('发送申请')
              .height(36)
              .alignSelf(ItemAlign.End)
              .enabled(this.toUserID.trim().length > 0)
              .onClick(() => {
                this.store.addFriend(this.toUserID.trim(), this.message.trim());
                this.toUserID = '';
                this.message = '';
              })
          }
          .width('100%')
          .padding(12)
          .backgroundColor('#FFFFFF')
          .borderRadius(10)
        }

        if (this.store.applications.length > 0) {
          ListItem() {
            Column({ space: 4 }) {
              Text(`好友申请（${this.store.applications.length}）`)
                .fontSize(15)
                .fontWeight(FontWeight.Medium)
              ForEach(this.store.applications, (app: AppItem) => {
                Row({ space: 10 }) {
                  avatar(initialOf(app.fromID), 36)
                  Column() {
                    Text(app.fromID)
                      .fontSize(14)
                    Text(app.message.length > 0 ? app.message : '请求加你为好友')
                      .fontSize(12)
                      .fontColor('#8A94A6')
                  }
                  .layoutWeight(1)
                  .alignItems(HorizontalAlign.Start)

                  Button('同意')
                    .fontSize(12)
                    .height(28)
                    .onClick(() => {
                      this.store.respondFriend(app.id, 'accept');
                    })
                  Button('拒绝')
                    .fontSize(12)
                    .height(28)
                    .backgroundColor('#F0F2F5')
                    .fontColor('#D54941')
                    .onClick(() => {
                      this.store.respondFriend(app.id, 'reject');
                    })
                }
                .width('100%')
                .padding({ top: 6, bottom: 6 })
              }, (app: AppItem) => app.id)
            }
            .width('100%')
            .padding(12)
            .backgroundColor('#FFFFFF')
            .borderRadius(10)
          }
        }

        ListItem() {
          Column({ space: 4 }) {
            Text(`好友列表（${this.store.friends.length}）`)
              .fontSize(15)
              .fontWeight(FontWeight.Medium)
            if (this.store.friends.length === 0) {
              Text('暂无好友')
                .fontSize(12)
                .fontColor('#8A94A6')
                .padding({ top: 6, bottom: 6 })
            }
            ForEach(this.store.friends, (f: FriendItem) => {
              Row({ space: 10 }) {
                avatar(initialOf(f.peerID), 36)
                Text(f.peerID)
                  .fontSize(14)
                  .layoutWeight(1)
                Button('发消息')
                  .fontSize(12)
                  .height(28)
                  .onClick(() => {
                    router.pushUrl({ url: 'pages/ChatPage', params: { peer: f.peerID } });
                  })
                Button('删除')
                  .fontSize(12)
                  .height(28)
                  .backgroundColor('#F0F2F5')
                  .fontColor('#D54941')
                  .onClick(() => {
                    this.store.removeFriend(f.peerID);
                  })
              }
              .width('100%')
              .padding({ top: 6, bottom: 6 })
            }, (f: FriendItem) => f.peerID)
          }
          .width('100%')
          .padding(12)
          .backgroundColor('#FFFFFF')
          .borderRadius(10)
        }
      }
      .layoutWeight(1)
      .padding({ left: 12, right: 12, bottom: 12 })
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#F3F5F7')
  }
}

// avatar 为用户 ID 首字母头像占位（全局 Builder，供多页面复用）。
@Builder
export function avatar(initial: string, size: number) {
  Column() {
    Text(initial)
      .fontColor(Color.White)
      .fontSize(size * 0.4)
      .fontWeight(FontWeight.Bold)
  }
  .width(size)
  .height(size)
  .justifyContent(FlexAlign.Center)
  .backgroundColor('#1F6FEB')
  .borderRadius(8)
}
