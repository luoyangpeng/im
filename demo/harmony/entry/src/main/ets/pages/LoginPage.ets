import { ConnectionState } from '@selfhosted/im';
import { IMStore } from '../viewmodel/IMStore';
import { IM_PRIMARY, IM_TEXT_SECONDARY, IM_TEXT_TERTIARY } from '../components/ImUi';

// 登录页：品牌区 + 表单，默认值对齐 configs/config.yaml，本地签发 UserSig（仅调试）。
@Entry
@Component
struct LoginPage {
  @State store: IMStore = IMStore.instance();
  @State wsUrl: string = 'ws://127.0.0.1:8080/ws';
  @State sdkAppID: string = '10001';
  @State userID: string = 'u_a';
  @State secret: string = 'dev_secret_change_me';
  @State showAdvanced: boolean = false;

  build() {
    Column() {
      // 顶部品牌区（对标 TUIKit 移动端渐变头图）
      Column() {
        Text('自建 IM')
          .fontSize(28)
          .fontWeight(FontWeight.Bold)
          .fontColor(Color.White)
        Text('会话 · 单聊 · 联系人 · 音视频信令')
          .fontSize(14)
          .fontColor('rgba(255,255,255,0.88)')
          .margin({ top: 10 })
          .lineHeight(22)
        Column({ space: 10 }) {
          this.heroStep('1', '快捷账号登录 u_a / u_b，双端互发消息')
          this.heroStep('2', '会话 + 发起单聊，体验文本、图片、撤回与已读')
          this.heroStep('3', '通讯录加好友；聊天栏可发起语音/视频信令')
        }
        .alignItems(HorizontalAlign.Start)
        .width('100%')
        .margin({ top: 28 })
      }
      .width('100%')
      .padding({ left: 28, right: 28, top: 48, bottom: 36 })
      .linearGradient({
        angle: 145,
        colors: [['#1C66E5', 0], ['#0D3F9C', 1]]
      })

      // 表单卡片
      Scroll() {
        Column({ space: 14 }) {
          Text('登录')
            .fontSize(22)
            .fontWeight(FontWeight.Medium)
            .fontColor('#000000E6')
          Text('测试密钥仅用于本地联调；生产须由业务服务端签发 UserSig')
            .fontSize(12)
            .fontColor(IM_TEXT_SECONDARY)
            .lineHeight(18)

          Row({ space: 6 }) {
            Text('快捷账号')
              .fontSize(12)
              .fontColor(IM_TEXT_TERTIARY)
            ForEach(['u_a', 'u_b', 'u_c'], (id: string) => {
              Text(id)
                .fontSize(13)
                .fontColor(IM_PRIMARY)
                .padding({ left: 10, right: 10, top: 4, bottom: 4 })
                .backgroundColor('rgba(28,102,229,0.08)')
                .borderRadius(4)
                .onClick(() => {
                  this.userID = id;
                })
            }, (id: string) => id)
          }
          .width('100%')
          .flexWrap(FlexWrap.Wrap)

          this.labeledInput('UserID', this.userID, 'u_a', false, (v: string) => {
            this.userID = v;
          })

          Button(this.store.state === ConnectionState.Connecting ? '登录中…' : '登录')
            .width('100%')
            .height(44)
            .fontSize(16)
            .backgroundColor(IM_PRIMARY)
            .enabled(this.store.state !== ConnectionState.Connecting)
            .onClick(() => {
              this.store.login(this.wsUrl.trim(), this.sdkAppID.trim(), this.userID.trim(), this.secret.trim());
            })

          Row() {
            Text(this.showAdvanced ? '收起高级配置' : '展开高级配置（WS / SDKAppID / 密钥）')
              .fontSize(12)
              .fontColor(IM_PRIMARY)
          }
          .width('100%')
          .justifyContent(FlexAlign.Center)
          .onClick(() => {
            this.showAdvanced = !this.showAdvanced;
          })

          if (this.showAdvanced) {
            this.labeledInput('WS 地址', this.wsUrl, 'ws://127.0.0.1:8080/ws', false, (v: string) => {
              this.wsUrl = v;
            })
            this.labeledInput('SDKAppID', this.sdkAppID, '10001', false, (v: string) => {
              this.sdkAppID = v;
            })
            this.labeledInput('测试密钥', this.secret, 'dev_secret_change_me', true, (v: string) => {
              this.secret = v;
            })
            Text('模拟器/真机请将 WS 改为电脑局域网 IP，如 ws://192.168.x.x:8080/ws')
              .fontSize(11)
              .fontColor(IM_TEXT_TERTIARY)
              .lineHeight(16)
          }
        }
        .width('100%')
        .padding({ left: 24, right: 24, top: 28, bottom: 32 })
      }
      .layoutWeight(1)
      .width('100%')
      .backgroundColor(Color.White)
      .borderRadius({ topLeft: 20, topRight: 20 })
      .margin({ top: -16 })
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#E8EEF8')
  }

  @Builder
  heroStep(num: string, text: string) {
    Row({ space: 10 }) {
      Text(num)
        .fontSize(12)
        .fontColor(Color.White)
        .width(22)
        .height(22)
        .textAlign(TextAlign.Center)
        .backgroundColor('rgba(255,255,255,0.22)')
        .borderRadius(11)
      Text(text)
        .fontSize(13)
        .fontColor('rgba(255,255,255,0.92)')
        .layoutWeight(1)
        .lineHeight(20)
    }
    .width('100%')
    .alignItems(VerticalAlign.Top)
  }

  @Builder
  labeledInput(label: string, value: string, placeholder: string, password: boolean, onChange: (v: string) => void) {
    Column({ space: 6 }) {
      Text(label)
        .fontSize(13)
        .fontColor(IM_TEXT_SECONDARY)
        .fontWeight(FontWeight.Medium)
      TextInput({ text: value, placeholder: placeholder })
        .height(44)
        .backgroundColor('#F3F4F6')
        .borderRadius(8)
        .type(password ? InputType.Password : InputType.Normal)
        .onChange(onChange)
    }
    .width('100%')
    .alignItems(HorizontalAlign.Start)
  }
}