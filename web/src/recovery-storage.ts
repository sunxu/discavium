// 启动先读取当前管理实例恢复域。历史会话不迁移到新库，不自动删除其他域记录。
let scope = "";

export async function initializeRecoveryScope() {
  const response = await fetch("/api/recovery-scope", { credentials: "same-origin", cache: "no-store" });
  if (!response.ok) throw new Error("管理库恢复域读取失败：" + response.status);
  const value = await response.json() as { scope?: string };
  if (typeof value.scope !== "string" || !/^[0-9a-f]{64}$/.test(value.scope)) throw new Error("管理库恢复域无效");
  scope = value.scope;
  document.documentElement.dataset.recoveryScope = scope;
}

export function recoveryHeaders(): Record<string, string> {
  if (!scope) throw new Error("尚未核查管理库恢复域");
  return { "X-Discavium-Recovery-Scope": scope };
}

function prefix() {
  if (!scope) throw new Error("尚未核查管理库恢复域");
  return "discavium:scope:" + scope + ":";
}

export const reviewStorage = {
  getItem(key: string) { return sessionStorage.getItem(prefix() + key); },
  setItem(key: string, value: string) { sessionStorage.setItem(prefix() + key, value); },
  removeItem(key: string) { sessionStorage.removeItem(prefix() + key); },
  keys() {
    const start = prefix(), keys: string[] = [];
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i);
      if (key?.startsWith(start)) keys.push(key.slice(start.length));
    }
    return keys;
  },
};
