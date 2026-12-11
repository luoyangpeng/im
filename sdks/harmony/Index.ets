// 自建 IM HarmonyOS SDK 聚合出口（HAR main 入口）。
export {
  SelfHostedIMClient,
  ConnectionState,
  MsgType,
  IMEventListener,
  IMCallback,
  JsonObject,
  asObj,
  asArr,
  asStr,
  asNum,
  asBool
} from './src/main/ets/SelfHostedIMClient';
export { GenerateTestUserSig } from './src/main/ets/GenerateTestUserSig';
