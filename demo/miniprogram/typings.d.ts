// 小程序运行时最小声明（避免引入完整 miniprogram-api-typings 依赖，Demo 从简）
declare const wx: any;
declare function App(opts: any): void;
declare function Page(opts: any): void;
declare function getApp<T = any>(): T;
declare function getCurrentPages(): any[];
declare function require(id: string): any;
declare const module: { exports: any };
declare function setInterval(handler: (...args: any[]) => void, timeout: number): any;
declare function clearInterval(handle: any): void;
declare function setTimeout(handler: (...args: any[]) => void, timeout: number): any;
declare function clearTimeout(handle: any): void;
