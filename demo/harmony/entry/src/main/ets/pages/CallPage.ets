import { router } from '@kit.ArkUI';
import { IMStore, initialOf } from '../viewmodel/IMStore';
import { avatar } from './MainPage';

// 通话页：呼出 / 来电 / 通话中 / 结束四态 UI；信令走 av.*，媒体为 mock Token 占位。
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
    Column({ space: 16 }) {
      Blank()

      avatar(initialOf(this.store.call.peer), 88)
      Text(this.store.call.peer)
        .fontSize(24)
        .fontColor(Color.White)

      this.statusBlock()

      // 媒体占位区：mock Token 与真实 RTC 对接说明
      Column() {
        Text(`信令演示环境：媒体房 Token 为服务端 mock（room_id: ${this.store.call.roomID.length > 0 ? this.store.call.roomID : '—'}）。\n接入真实 RTC 后，此处渲染本地/远端画面，并用该 Token 进房。`)
          .fontSize(12)
          .fontColor('#6B7280')
          .textAlign(TextAlign.Center)
          .padding(24)
      }
      .width('90%')
      .height(180)
      .justifyContent(FlexAlign.Center)
      .backgroundColor('#1D242F')
      .borderRadius(12)
      .border({ width: 1, color: '#374151', style: BorderStyle.Dashed })

      // 操作按钮区
      Row({ space: 48 }) {
        if (this.store.call.phase === 'outgoing') {
          this.circleAction('✕', '取消', '#D54941')
        } else if (this.store.call.phase === 'incoming') {
          this.circleAction('✕', '拒绝', '#D54941')
          this.circleAction('✓', '接听', '#2BA471')
        } else if (this.store.call.phase === 'inCall') {
          this.circleAction('✕', '挂断', '#D54941')
        } else {
          Button('返回')
            .height(40)
            .padding({ left: 32, right: 32 })
            .onClick(() => {
              this.store.dismissCall();
              router.back();
            })
        }
      }

      Text(`call_id: ${this.store.call.callID.length > 0 ? this.store.call.callID : '—'} · token: ${this.store.call.token.length > 0 ? this.store.call.token : '—'}`)
        .fontSize(10)
        .fontColor('#4B5563')
        .maxLines(1)
        .textOverflow({ overflow: TextOverflow.Ellipsis })
        .padding({ left: 24, right: 24 })

      Blank()
    }
    .width('100%')
    .height('100%')
    .backgroundColor('#14181F')
    .padding(24)
  }

  @Builder
  statusBlock() {
    if (this.store.call.phase === 'outgoing') {
      Text(`正在等待对方接听（${this.store.call.mediaType === 'audio' ? '语音' : '视频'}通话）…`)
        .fontSize(14)
        .fontColor('#8A94A6')
    } else if (this.store.call.phase === 'incoming') {
      Text(`邀请你进行${this.store.call.mediaType === 'audio' ? '语音' : '视频'}通话…`)
        .fontSize(14)
        .fontColor('#8A94A6')
    } else if (this.store.call.phase === 'inCall') {
      Column({ space: 8 }) {
        Text(this.durationText())
          .fontSize(40)
          .fontColor(Color.White)
          .fontWeight(FontWeight.Medium)
        Text(`通话中（${this.store.call.mediaType === 'audio' ? '语音' : '视频'}）`)
          .fontSize(13)
          .fontColor('#8A94A6')
      }
    } else if (this.store.call.phase === 'ended') {
      Text(`通话已结束${this.store.call.reason.length > 0 ? '：' + this.store.call.reason : ''}`)
        .fontSize(14)
        .fontColor('#8A94A6')
    } else {
      Text('')
    }
  }

  @Builder
  circleAction(symbol: string, label: string, color: string) {
    Column({ space: 6 }) {
      Button(symbol)
        .width(64)
        .height(64)
        .fontSize(22)
        .backgroundColor(color)
        .onClick(() => {
          this.onAction(label);
        })
      Text(label)
        .fontSize(12)
        .fontColor('#8A94A6')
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
