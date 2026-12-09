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

export const archiveRequestKey = "discavium:ungrouped-confirm";
export const archiveBatchKey = "discavium:ungrouped-batch";

// 仅冻结后的明确建档请求跨浏览器进程保留；未提交草稿仍留在当前标签页。
// 中间开发版的旧 sessionStorage 不自动迁入持久域，不删除其他域的记录。
function backing(key: string): Storage {
  return key === archiveRequestKey || key === archiveBatchKey ? localStorage : sessionStorage;
}

// 整个建档请求/批次占用同一管理实例锁；跨标签页不可用新内容覆盖未决记录。
// 浏览器关闭会释放锁，但发送前写入的冻结记录保留，恢复只重放原请求。
export async function withArchiveSubmission<T>(action: () => Promise<T>): Promise<T> {
  if (!navigator.locks) throw new Error("浏览器不支持跨标签页安全确认，请使用支持 Web Locks 的浏览器");
  return navigator.locks.request(prefix() + "archive-submit", { ifAvailable: true }, async lock => {
    if (!lock) throw new Error("另一标签页正在确认档案，请核查原冻结请求后继续");
    return action();
  });
}

export const reviewStorage = {
  getItem(key: string) { return backing(key).getItem(prefix() + key); },
  setItem(key: string, value: string) { backing(key).setItem(prefix() + key, value); },
  removeItem(key: string) { backing(key).removeItem(prefix() + key); },
  keys() {
    const start = prefix(), keys = new Set<string>();
    for (const store of [sessionStorage, localStorage]) {
      for (let i = 0; i < store.length; i++) {
        const key = store.key(i);
        if (key?.startsWith(start)) {
          const logical = key.slice(start.length);
          if (backing(logical) === store) keys.add(logical);
        }
      }
    }
    return Array.from(keys);
  },
};
