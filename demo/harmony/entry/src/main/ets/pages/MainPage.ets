import { router } from '@kit.ArkUI';
import { AppItem, ConvItem, FriendItem, IMStore, formatTime, initialOf, msgPreview } from '../viewmodel/IMStore';
import {
  IM_BG_FUNCTION,
  IM_DANGER,
  IM_PRIMARY,
  IM_TEXT_PRIMARY,
  IM_TEXT_SECONDARY,
  IM_TEXT_TERTIARY,
  iconSquareBtn,
  imAvatar,
  unreadBadge
} from '../components/ImUi';

// 主界面：底部 Tab「会话 / 通讯录」，对齐腾讯云 IM 移动端经典布局。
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
      .tabBar(this.bottomTab('会话', 0, '💬', this.store.unreadTotal))

      TabContent() {
        ContactTab()
      }
      .tabBar(this.bottomTab('通讯录', 1, '📇', this.store.applications.length))
    }
    .barHeight(56)
    .barBackgroundColor('#FFFFFF')
    .onChange((index: number) => {
      this.tab = index;
    })
  }

  @Builder
  bottomTab(title: string, index: number, icon: string, badge: number) {
    Column({ space: 2 }) {
      Stack({ alignContent: Alignment.TopEnd }) {
        Text(icon)
          .fontSize(22)
          .opacity(this.tab === index ? 1 : 0.55)
        if (badge > 0) {
          Text(badge > 99 ? '99+' : `${badge}`)
            .fontSize(9)
            .fontColor(Color.White)
            .padding({ left: 4, right: 4 })
            .backgroundColor(IM_DANGER)
            .borderRadius(8)
            .margin({ top: -2, right: -10 })
        }
      }

      Text(title)
        .fontSize(11)
        .fontColor(this.tab === index ? IM_PRIMARY : IM_TEXT_TERTIARY)
        .fontWeight(this.tab === index ? FontWeight.Medium : FontWeight.Normal)
    }
    .width('100%')
    .height('100%')
    .justifyContent(FlexAlign.Center)
    .padding({ top: 6, bottom: 4 })
  }
}

// 会话列表：搜索、发起单聊、未读角标与空态。
@Component
struct ConversationTab {
  @State store: IMStore = IMStore.instance();
  @State keyword: string = '';
  @State createOpen: boolean = false;
  @State newPeer: string = '';

  build() {
    Stack({ alignContent: Alignment.Top }) {
      Column() {
        Row() {
          Column() {
            Text('消息')
              .fontSize(18)
              .fontWeight(FontWeight.Medium)
              .fontColor(IM_TEXT_PRIMARY)
            if (this.store.userId.length > 0) {
              Text(this.store.userId)
                .fontSize(11)
                .fontColor(IM_TEXT_TERTIARY)
                .margin({ top: 2 })
            }
          }
          .alignItems(HorizontalAlign.Start)
          .layoutWeight(1)

          Text('退出')
            .fontSize(13)
            .fontColor(IM_DANGER)
            .padding({ left: 8, right: 8, top: 6, bottom: 6 })
            .onClick(() => {
              this.store.logout();
            })
        }
        .width('100%')
        .padding({ left: 16, right: 16, top: 14, bottom: 10 })

        Row({ space: 8 }) {
          TextInput({ text: this.keyword, placeholder: '搜索会话' })
            .layoutWeight(1)
            .height(36)
            .backgroundColor(IM_BG_FUNCTION)
            .borderRadius(6)
            .onChange((v: string) => {
              this.keyword = v;
            })
          iconSquareBtn('+', () => {
            this.createOpen = true;
          })
        }
        .width('100%')
        .padding({ left: 12, right: 12, bottom: 8 })

        if (this.filteredConvs().length === 0) {
          Column({ space: 8 }) {
            Text('💬')
              .fontSize(48)
              .opacity(0.5)
            Text('暂无会话')
              .fontSize(15)
              .fontColor(IM_TEXT_SECONDARY)
            Text('点击右上角 + 发起第一个会话')
              .fontSize(12)
              .fontColor(IM_TEXT_TERTIARY)
          }
          .layoutWeight(1)
          .justifyContent(FlexAlign.Center)
        } else {
          List() {
            ForEach(this.filteredConvs(), (conv: ConvItem) => {
              ListItem() {
                this.convRow(conv)
              }
            }, (conv: ConvItem) => conv.id)
          }
          .layoutWeight(1)
          .divider({ strokeWidth: 0.5, color: 'rgba(0,0,0,0.06)', startMargin: 72 })
        }
      }
      .width('100%')
      .height('100%')
      .backgroundColor('#FFFFFF')

      if (this.createOpen) {
        this.createChatSheet()
      }
    }
    .width('100%')
    .height('100%')
  }

  private filteredConvs(): Array<ConvItem> {
    const kw = this.keyword.trim().toLowerCase();
    if (kw.length === 0) {
      return this.store.conversations;
    }
    return this.store.conversations.filter((c: ConvItem) => {
      return c.peerID.toLowerCase().includes(kw);
    });
  }

  @Builder
  convRow(conv: ConvItem) {
    Row({ space: 12 }) {
      imAvatar(conv.peerID, initialOf(conv.peerID), 44)
      Column({ space: 4 }) {
        Row() {
          Text(conv.peerID)
            .fontSize(15)
            .fontWeight(FontWeight.Medium)
            .fontColor(IM_TEXT_PRIMARY)
            .layoutWeight(1)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
          Text(formatTime(conv.timeText))
            .fontSize(11)
            .fontColor(IM_TEXT_TERTIARY)
        }
        .width('100%')

        Row() {
          Text((conv.pinned ? '[置顶] ' : '') + conv.preview)
            .fontSize(13)
            .fontColor(IM_TEXT_SECONDARY)
            .layoutWeight(1)
            .maxLines(1)
            .textOverflow({ overflow: TextOverflow.Ellipsis })
          unreadBadge(conv.unread)
        }
        .width('100%')
        .alignItems(VerticalAlign.Center)
      }
      .layoutWeight(1)
    }
    .width('100%')
    .padding({ left: 14, right: 14, top: 12, bottom: 12 })
    .backgroundColor(conv.pinned ? '#FAFAFA' : Color.Transparent)
    .onClick(() => {
      router.pushUrl({ url: 'pages/ChatPage', params: { peer: conv.peerID } });
    })
  }

  @Builder
  createChatSheet() {
    Column() {
      Column()
        .width('100%')
        .layoutWeight(1)
        .backgroundColor('rgba(0,0,0,0.45)')
        .onClick(() => {
          this.createOpen = false;
        })

      Column({ space: 16 }) {
        Text('发起会话')
          .fontSize(17)
          .fontWeight(FontWeight.Medium)
          .width('100%')
          .textAlign(TextAlign.Center)

        TextInput({ text: this.newPeer, placeholder: '输入对方 UserID，如 u_b' })
          .height(44)
          .backgroundColor(IM_BG_FUNCTION)
          .borderRadius(8)
          .onChange((v: string) => {
            this.newPeer = v;
          })
          .onSubmit(() => {
            this.confirmCreate();
          })

        if (this.store.friends.length > 0) {
          Text('从好友中选择')
            .fontSize(12)
            .fontColor(IM_TEXT_TERTIARY)
            .width('100%')
          List() {
            ForEach(this.store.friends, (f: FriendItem) => {
              ListItem() {
                Row({ space: 10 }) {
                  imAvatar(f.peerID, initialOf(f.peerID), 32)
                  Text(f.peerID)
                    .fontSize(14)
                    .fontColor(IM_TEXT_PRIMARY)
                }
                .width('100%')
                .padding({ top: 8, bottom: 8 })
                .onClick(() => {
                  this.createOpen = false;
                  router.pushUrl({ url: 'pages/ChatPage', params: { peer: f.peerID } });
                })
              }
            }, (f: FriendItem) => f.peerID)
          }
          .height(Math.min(this.store.friends.length * 48, 200))
        }

        Row({ space: 12 }) {
          Button('取消')
            .layoutWeight(1)
            .height(40)
            .backgroundColor(IM_BG_FUNCTION)
            .fontColor(IM_TEXT_PRIMARY)
            .onClick(() => {
              this.createOpen = false;
            })
          Button('开始聊天')
            .layoutWeight(1)
            .height(40)
            .backgroundColor(IM_PRIMARY)
            .enabled(this.newPeer.trim().length > 0)
            .onClick(() => {
              this.confirmCreate();
            })
        }
        .width('100%')
      }
      .width('100%')
      .padding(20)
      .backgroundColor(Color.White)
      .borderRadius({ topLeft: 16, topRight: 16 })
    }
    .width('100%')
    .height('100%')
  }

  private confirmCreate(): void {
    const peer = this.newPeer.trim();
    if (peer.length === 0 || peer === this.store.userId) {
      return;
    }
    this.newPeer = '';
    this.createOpen = false;
    router.pushUrl({ url: 'pages/ChatPage', params: { peer } });
  }
}

// 通讯录：新的好友入口、好友列表与添加好友。
@Component
struct ContactTab {
  @State store: IMStore = IMStore.instance();
  @State panel: string = 'list';
  @State addOpen: boolean = false;
  @State toUserID: string = '';
  @State verifyMsg: string = '';

  build() {
    Stack({ alignContent: Alignment.Top }) {
      Column() {
        Row() {
          if (this.panel === 'applications') {
            Text('‹')
              .fontSize(22)
              .fontColor(IM_PRIMARY)
              .width(32)
              .onClick(() => {
                this.panel = 'list';
              })
          }
          Text(this.panel === 'applications' ? '新的好友' : '联系人')
            .fontSize(18)
            .fontWeight(FontWeight.Medium)
            .fontColor(IM_TEXT_PRIMARY)
            .layoutWeight(1)
          if (this.panel === 'list') {
            iconSquareBtn('+', () => {
              this.addOpen = true;
            })
          }
        }
        .width('100%')
        .height(52)
        .padding({ left: 14, right: 14 })
        .alignItems(VerticalAlign.Center)
        .border({ width: { bottom: 0.5 }, color: 'rgba(0,0,0,0.08)' })

        if (this.panel === 'list') {
          this.contactList()
        } else {
          this.applicationList()
        }
      }
      .width('100%')
      .height('100%')
      .backgroundColor('#FFFFFF')

      if (this.addOpen) {
        this.addFriendSheet()
      }
    }
    .width('100%')
    .height('100%')
  }

  @Builder
  contactList() {
    List() {
      ListItem() {
        Row({ space: 12 }) {
          Column() {
            Text('👤')
              .fontSize(20)
          }
          .width(40)
          .height(40)
          .justifyContent(FlexAlign.Center)
          .backgroundColor('#FA9D3B')
          .borderRadius(6)

          Text('新的好友')
            .fontSize(15)
            .fontColor(IM_TEXT_PRIMARY)
            .layoutWeight(1)
          unreadBadge(this.store.applications.length)
        }
        .width('100%')
        .padding({ left: 14, right: 14, top: 12, bottom: 12 })
        .onClick(() => {
          this.panel = 'applications';
        })
      }

      ListItem() {
        Text(`好友 · ${this.store.friends.length}`)
          .fontSize(12)
          .fontColor(IM_TEXT_TERTIARY)
          .padding({ left: 16, top: 10, bottom: 6 })
      }

      if (this.store.friends.length === 0) {
        ListItem() {
          Text('暂无好友，点击右上角 + 添加')
            .fontSize(12)
            .fontColor(IM_TEXT_TERTIARY)
            .padding({ left: 16, right: 16, top: 8, bottom: 16 })
        }
      }

      ForEach(this.store.friends, (f: FriendItem) => {
        ListItem() {
          Row({ space: 12 }) {
            imAvatar(f.peerID, initialOf(f.peerID), 40)
            Column({ space: 2 }) {
              Text(f.peerID)
                .fontSize(15)
                .fontWeight(FontWeight.Medium)
                .fontColor(IM_TEXT_PRIMARY)
              Text(f.peerID)
                .fontSize(12)
                .fontColor(IM_TEXT_TERTIARY)
            }
            .alignItems(HorizontalAlign.Start)
            .layoutWeight(1)
          }
          .width('100%')
          .padding({ left: 14, right: 14, top: 10, bottom: 10 })
          .onClick(() => {
            router.pushUrl({ url: 'pages/ChatPage', params: { peer: f.peerID } });
          })
        }
      }, (f: FriendItem) => f.peerID)
    }
    .layoutWeight(1)
    .divider({ strokeWidth: 0.5, color: 'rgba(0,0,0,0.06)', startMargin: 66 })
  }

  @Builder
  applicationList() {
    if (this.store.applications.length === 0) {
      Column() {
        Text('暂无新的好友申请')
          .fontSize(13)
          .fontColor(IM_TEXT_TERTIARY)
      }
      .layoutWeight(1)
      .justifyContent(FlexAlign.Center)
    } else {
      List() {
        ForEach(this.store.applications, (app: AppItem) => {
          ListItem() {
            Row({ space: 12 }) {
              imAvatar(app.fromID, initialOf(app.fromID), 44)
              Column({ space: 4 }) {
                Text(app.fromID)
                  .fontSize(15)
                  .fontColor(IM_TEXT_PRIMARY)
                Text(app.message.length > 0 ? app.message : '请求加你为好友')
                  .fontSize(12)
                  .fontColor(IM_TEXT_SECONDARY)
                  .maxLines(2)
                  .textOverflow({ overflow: TextOverflow.Ellipsis })
                Row({ space: 8 }) {
                  Button('同意')
                    .height(30)
                    .fontSize(13)
                    .backgroundColor(IM_PRIMARY)
                    .onClick(() => {
                      this.store.respondFriend(app.id, 'accept');
                    })
                  Button('拒绝')
                    .height(30)
                    .fontSize(13)
                    .backgroundColor(IM_BG_FUNCTION)
                    .fontColor(IM_DANGER)
                    .onClick(() => {
                      this.store.respondFriend(app.id, 'reject');
                    })
                }
                .margin({ top: 6 })
              }
              .layoutWeight(1)
              .alignItems(HorizontalAlign.Start)
            }
            .width('100%')
            .padding({ left: 14, right: 14, top: 14, bottom: 14 })
          }
        }, (app: AppItem) => app.id)
      }
      .layoutWeight(1)
    }
  }

  @Builder
  addFriendSheet() {
    Column() {
      Column()
        .width('100%')
        .layoutWeight(1)
        .backgroundColor('rgba(0,0,0,0.45)')
        .onClick(() => {
          this.addOpen = false;
        })

      Column({ space: 14 }) {
        Text('添加好友')
          .fontSize(17)
          .fontWeight(FontWeight.Medium)
          .width('100%')
          .textAlign(TextAlign.Center)

        Column({ space: 6 }) {
          Text('UserID')
            .fontSize(13)
            .fontColor(IM_TEXT_SECONDARY)
          TextInput({ text: this.toUserID, placeholder: '如 u_b' })
            .height(44)
            .backgroundColor(IM_BG_FUNCTION)
            .borderRadius(8)
            .onChange((v: string) => {
              this.toUserID = v;
            })
        }
        .alignItems(HorizontalAlign.Start)
        .width('100%')

        Column({ space: 6 }) {
          Text('验证信息')
            .fontSize(13)
            .fontColor(IM_TEXT_SECONDARY)
          TextInput({ text: this.verifyMsg, placeholder: '我是…' })
            .height(44)
            .backgroundColor(IM_BG_FUNCTION)
            .borderRadius(8)
            .onChange((v: string) => {
              this.verifyMsg = v;
            })
        }
        .alignItems(HorizontalAlign.Start)
        .width('100%')

        Row({ space: 12 }) {
          Button('取消')
            .layoutWeight(1)
            .height(40)
            .backgroundColor(IM_BG_FUNCTION)
            .fontColor(IM_TEXT_PRIMARY)
            .onClick(() => {
              this.addOpen = false;
            })
          Button('发送申请')
            .layoutWeight(1)
            .height(40)
            .backgroundColor(IM_PRIMARY)
            .enabled(this.toUserID.trim().length > 0)
            .onClick(() => {
              this.store.addFriend(this.toUserID.trim(), this.verifyMsg.trim());
              this.toUserID = '';
              this.verifyMsg = '';
              this.addOpen = false;
            })
        }
        .width('100%')
      }
      .width('100%')
      .padding(20)
      .backgroundColor(Color.White)
      .borderRadius({ topLeft: 16, topRight: 16 })
    }
    .width('100%')
    .height('100%')
  }
}