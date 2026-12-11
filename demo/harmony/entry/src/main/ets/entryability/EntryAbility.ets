import { AbilityConstant, UIAbility, Want } from '@kit.AbilityKit';
import { window } from '@kit.ArkUI';
import { IMStore } from '../viewmodel/IMStore';

// EntryAbility 为 Demo 主入口：加载登录页；回前台时触发 SDK 快速探测/重连。
export default class EntryAbility extends UIAbility {
  onCreate(_want: Want, _launchParam: AbilityConstant.LaunchParam): void {
  }

  onWindowStageCreate(windowStage: window.WindowStage): void {
    windowStage.loadContent('pages/LoginPage', (err) => {
      if (err.code) {
        console.error(`[IMDemo] loadContent failed: ${err.code} ${err.message}`);
      }
    });
  }

  onForeground(): void {
    IMStore.instance().client?.onAppForeground();
  }
}
