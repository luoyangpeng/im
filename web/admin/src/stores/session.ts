import { defineStore } from "pinia";
import { computed, ref } from "vue";
import {
  clearSession,
  isConfigured,
  loadSession,
  saveSession,
  type AdminSession,
} from "@/session";
import { adminFetch, healthz } from "@/api/client";

export const useSessionStore = defineStore("session", () => {
  const session = ref<AdminSession>(loadSession());
  const connected = ref(false);
  const health = ref<unknown>(null);
  const lastError = ref("");

  const configured = computed(() => isConfigured(session.value));

  function persist(next: AdminSession) {
    session.value = { ...next };
    saveSession(session.value);
  }

  async function probe(): Promise<boolean> {
    lastError.value = "";
    try {
      health.value = await healthz(session.value.apiBase);
      const res = await adminFetch("GET", "/v1/admin/accounts/_probe_", {
        session: session.value,
      });
      // 签名失败
      if (res.code === 1001 || res.code === 1002 || /signature|sig/i.test(res.msg || "")) {
        connected.value = false;
        lastError.value = res.msg || "AdminSig 校验失败";
        return false;
      }
      // 账号不存在 / 参数非法也视为签名链路可用
      connected.value = true;
      return true;
    } catch (e) {
      connected.value = false;
      lastError.value = e instanceof Error ? e.message : String(e);
      return false;
    }
  }

  function logout() {
    clearSession();
    session.value = loadSession();
    connected.value = false;
    health.value = null;
  }

  return { session, connected, health, lastError, configured, persist, probe, logout };
});
