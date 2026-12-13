// What came of a Remount (System health, the folder picker), in words: the codes are
// the pipeline's (cluster/remount.py).
type T = (key: string, vars?: Record<string, string | number>) => string;

const CODES = new Set([
  "mounted",
  "already_mounted",
  "not_empty",
  "mount_failed",
  "mount_timeout",
  "not_answering",
  "busy",
  "no_definition",
  "not_in_path_map",
  "invalid_definition",
  "needs_root",
  "container",
  "not_ready",
  "unsupported_platform",
  "smb",
]);

/** The NAS refused this computer: its NFS rule, not the address, is what to look at. */
const DENIED = /permission denied|access denied|not permitted/i;

export function remountCodeText(
  t: T,
  code: string | undefined,
  machine: string,
  message?: string | null
): string {
  if (!code) return "";
  if (!CODES.has(code)) return `${code}${message ? `: ${message}` : ""}`;
  const key = code === "not_empty" && message ? "not_empty_named" : code;
  const text = t(`health.storage.code.${key}`, { message: message ?? "", machine });
  return code === "mount_failed" && DENIED.test(message ?? "")
    ? `${text} ${t("health.storage.deniedHint")}`
    : text;
}
