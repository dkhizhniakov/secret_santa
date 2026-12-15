/**
 * Returns `target` only if it is a safe same-origin relative path
 * (single leading "/", no "//" or "/\" prefix, no backslashes, no scheme,
 * no control characters). Otherwise returns `fallback`.
 */
export function safeRedirect(
  target: string | null | undefined,
  fallback = "/"
): string {
  if (typeof target !== "string" || target.length === 0) return fallback;
  if (!target.startsWith("/")) return fallback;
  if (target.startsWith("//")) return fallback;
  if (target.includes("\\")) return fallback;
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(target)) return fallback;
  // Reject percent-encoded backslash / slash tricks at the start (/%5c, /%2f)
  if (/^\/%(5c|2f)/i.test(target)) return fallback;
  // Reject any scheme-looking token before the first "?" or "#" (e.g. /javascript:...)
  const path = target.split(/[?#]/, 1)[0];
  if (/^\/+[a-z][a-z0-9+.-]*:/i.test(path)) return fallback;
  return target;
}
