import { router } from '@kit.ArkUI';
import { IMStore, initialOf } from '../viewmodel/IMStore';
import { IM_DANGER, IM_SUCCESS, IM_TEXT_TERTIARY, imAvatar } from '../components/ImUi';

// 通话页：深色全屏四态 UI（呼出 / 来电 / 通话中 / 结束）；信令走 av.*，媒体为 mock Token 占位。
@Entry
@Component
struct CallPage {
  @State store: IMStore = IMStore.instance();
  @State now: number = Date.now();
  private timer: number = -1;

  aboutToAppear(): void {
    this.timer = setInterval(() => {
      this.now = Date.now();
    }, 1000);
  }

  aboutToDisappear(): void {
    if (this.timer >= 0) {
      clearInterval(this.timer);
      this.timer = -1;
    }
  }

  build() {
    Column({ space: 0 }) {
      Blank()

      imAvatar(this.store.call.peer, initialOf(this.store.call.peer), 96, true)
      Text(this.store.call.peer)
        .fontSize(24)
        .fontColor(Color.White)
        .fontWeight(FontWeight.Medium)
        .margin({ top: 20 })

      Column() {
        this.statusBlock()
      }
      .margin({ top: 12, bottom: 8 })

      Column() {
        Text(`信令演示：媒体房 Token 为服务端 mock（room: ${this.store.call.roomID.length > 0 ? this.store.call.roomID : '—'}）。接入真实 RTC 后在此渲染本地/远端画面并用 Token 进房。`)
          .fontSize(12)
          .fontColor('#6B7280')
          .textAlign(TextAlign.Center)
          .lineHeight(18)
          .padding({ left: 24, right: 24 })
      }
      .width('90%')
      .height(160)
      .justifyContent(FlexAlign.Center)
      .backgroundColor('#1D242F')
      .borderRadius(8)
      .border({ width: 1, color: '#374151', style: BorderStyle.Dashed })
      .margin({ top: 16, bottom: 36 })

      this.actionRow()

      Blank()

      Text(`call_id: ${this.store.call.callID.length > 0 ? this.store.call.callID : '—'} · token: ${this.store.call.token.length > 0 ? this.store.call.token : '—'}`)
        .fontSize(10)
        .fontColor('#4B5563')
        .maxLines(1)
        .textOverflow({ overflow: TextOverflow.Ellipsis })
        .padding({ left: 20, right: 20, bottom: 16 })
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#14181F')
  }

  @Builder
  statusBlock() {
    if (this.store.call.phase === 'outgoing') {
      Text(`正在等待对方接听（${this.mediaLabel()}）…`)
        .fontSize(14)
        .fontColor(IM_TEXT_TERTIARY)
    } else if (this.store.call.phase === 'incoming') {
      Text(`邀请你进行${this.mediaLabel()}…`)
        .fontSize(14)
        .fontColor(IM_TEXT_TERTIARY)
    } else if (this.store.call.phase === 'inCall') {
      Column({ space: 8 }) {
        Text(this.durationText())
          .fontSize(40)
          .fontColor(Color.White)
          .fontWeight(FontWeight.Medium)
          .fontFamily('monospace')
        Text(`通话中（${this.mediaLabel()}）`)
          .fontSize(13)
          .fontColor(IM_TEXT_TERTIARY)
      }
    } else if (this.store.call.phase === 'ended') {
      Text(`通话已结束${this.store.call.reason.length > 0 ? '：' + this.store.call.reason : ''}`)
        .fontSize(14)
        .fontColor(IM_TEXT_TERTIARY)
        .padding({ left: 32, right: 32 })
        .textAlign(TextAlign.Center)
    } else {
      Text('')
    }
  }

  @Builder
  actionRow() {
    Row({ space: 48 }) {
      if (this.store.call.phase === 'outgoing') {
        this.circleAction('✕', '取消', IM_DANGER)
      } else if (this.store.call.phase === 'incoming') {
        this.circleAction('✕', '拒绝', IM_DANGER)
        this.circleAction('✓', '接听', IM_SUCCESS)
      } else if (this.store.call.phase === 'inCall') {
        this.circleAction('✕', '挂断', IM_DANGER)
      } else {
        Button('返回')
          .height(44)
          .padding({ left: 40, right: 40 })
          .backgroundColor('#2A3140')
          .fontColor(Color.White)
          .onClick(() => {
            this.store.dismissCall();
            router.back();
          })
      }
    }
    .justifyContent(FlexAlign.Center)
  }

  private mediaLabel(): string {
    return this.store.call.mediaType === 'audio' ? '语音通话' : '视频通话';
  }

  @Builder
  circleAction(symbol: string, label: string, color: string) {
    Column({ space: 8 }) {
      Button(symbol)
        .width(64)
        .height(64)
        .fontSize(24)
        .fontColor(Color.White)
        .backgroundColor(color)
        .borderRadius(32)
        .onClick(() => {
          this.onAction(label);
        })
      Text(label)
        .fontSize(12)
        .fontColor(IM_TEXT_TERTIARY)
    }
  }

  private onAction(label: string): void {
    switch (label) {
      case '取消':
        this.store.cancelCall();
        router.back();
        break;
      case '拒绝':
        this.store.rejectCall();
        router.back();
        break;
      case '接听':
        this.store.acceptCall();
        break;
      case '挂断':
        this.store.hangupCall();
        router.back();
        break;
      default:
        break;
    }
  }

  private durationText(): string {
    if (this.store.call.startedAt <= 0) {
      return '00:00';
    }
    const total = Math.max(0, Math.floor((this.now - this.store.call.startedAt) / 1000));
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const mm = m < 10 ? `0${m}` : `${m}`;
    const ss = s < 10 ? `0${s}` : `${s}`;
    if (h > 0) {
      const hh = h < 10 ? `0${h}` : `${h}`;
      return `${hh}:${mm}:${ss}`;
    }
    return `${mm}:${ss}`;
  }
}