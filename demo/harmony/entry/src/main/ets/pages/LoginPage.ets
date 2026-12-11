import { ConnectionState } from '@selfhosted/im';
import { IMStore } from '../viewmodel/IMStore';

// 登录页：默认值对齐 configs/config.yaml 开发配置，本地签发 UserSig（仅调试）。
@Entry
@Component
struct LoginPage {
  @State store: IMStore = IMStore.instance();
  @State wsUrl: string = 'ws://127.0.0.1:8080/ws';
  @State sdkAppID: string = '10001';
  @State userID: string = 'u_a';
  @State secret: string = 'dev_secret_change_me';

  build() {
    Column({ space: 14 }) {
      Text('自建 IM HarmonyOS Demo')
        .fontSize(22)
        .fontWeight(FontWeight.Bold)
      Text('快速跑通单聊 / 会话 / 好友 / 音视频信令')
        .fontSize(13)
        .fontColor('#8A94A6')

      Row({ space: 4 }) {
        Text('快捷账号：')
          .fontSize(13)
          .fontColor('#8A94A6')
        ForEach(['u_a', 'u_b', 'u_c'], (id: string) => {
          Button(id)
            .fontSize(13)
            .height(28)
            .padding({ left: 12, right: 12 })
            .backgroundColor('#EAF2FE')
            .fontColor('#1F6FEB')
            .onClick(() => {
              this.userID = id;
            })
        }, (id: string) => id)
      }
      .width('100%')

      TextInput({ text: this.wsUrl, placeholder: 'WS 地址' })
        .onChange((v: string) => {
          this.wsUrl = v;
        })
      TextInput({ text: this.sdkAppID, placeholder: 'SDKAppID' })
        .onChange((v: string) => {
          this.sdkAppID = v;
        })
      TextInput({ text: this.userID, placeholder: 'UserID' })
        .onChange((v: string) => {
          this.userID = v;
        })
      TextInput({ text: this.secret, placeholder: '测试密钥' })
        .type(InputType.Password)
        .onChange((v: string) => {
          this.secret = v;
        })

      Button(this.store.state === ConnectionState.Connecting ? '登录中…' : '登录')
        .width('100%')
        .height(44)
        .enabled(this.store.state !== ConnectionState.Connecting)
        .onClick(() => {
          this.store.login(this.wsUrl.trim(), this.sdkAppID.trim(), this.userID.trim(), this.secret.trim());
        })

      Text('测试密钥仅用于本地调试签发 UserSig，生产环境必须由业务服务端签发')
        .fontSize(12)
        .fontColor('#D54941')
      Text('模拟器/真机请把 WS 地址改为电脑局域网 IP（如 ws://192.168.x.x:8080/ws）')
        .fontSize(11)
        .fontColor('#8A94A6')
    }
    .width('100%')
    .height('100%')
    .justifyContent(FlexAlign.Center)
    .padding(24)
    .backgroundColor('#F3F5F7')
  }
}
