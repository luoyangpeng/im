/** 管理台本地会话配置（仅存 sessionStorage，开发联调用途）。 */

export interface AdminSession {
  apiBase: string;
  sdkAppID: string;
  adminUser: string;
  keyID: string;
  secret: string;
}

const STORAGE_KEY = "im_admin_session_v1";

const defaults: AdminSession = {
  apiBase: "",
  sdkAppID: "10001",
  adminUser: "administrator",
  keyID: "k_2026_01",
  secret: "dev_admin_secret_change_me",
};

export function loadSession(): AdminSession {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY);
    if (!raw) return { ...defaults };
    const parsed = JSON.parse(raw) as Partial<AdminSession>;
    return {
      apiBase: typeof parsed.apiBase === "string" ? parsed.apiBase : defaults.apiBase,
      sdkAppID: typeof parsed.sdkAppID === "string" && parsed.sdkAppID ? parsed.sdkAppID : defaults.sdkAppID,
      adminUser:
        typeof parsed.adminUser === "string" && parsed.adminUser ? parsed.adminUser : defaults.adminUser,
      keyID: typeof parsed.keyID === "string" ? parsed.keyID : defaults.keyID,
      secret: typeof parsed.secret === "string" ? parsed.secret : defaults.secret,
    };
  } catch {
    return { ...defaults };
  }
}

export function saveSession(session: AdminSession): void {
  sessionStorage.setItem(STORAGE_KEY, JSON.stringify(session));
}

export function clearSession(): void {
  sessionStorage.removeItem(STORAGE_KEY);
}

export function isConfigured(session: AdminSession): boolean {
  return Boolean(session.sdkAppID && session.adminUser && session.secret);
}
