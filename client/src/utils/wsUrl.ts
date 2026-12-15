export interface WsLocation {
  protocol: string;
  host: string;
}

/**
 * Builds the chat WebSocket URL.
 * - absolute apiUrl (http(s)://...): ws scheme follows the API URL scheme
 * - relative apiUrl (/api): current host, scheme follows the page protocol
 * - empty/other: current host with /api
 */
export function buildWsUrl(
  apiUrl: string | undefined,
  location: WsLocation,
  raffleId: string,
  token: string,
  path: string = "chat/ws"
): string {
  const base = (apiUrl || "").replace(/\/+$/, "");
  let scheme = location.protocol === "https:" ? "wss:" : "ws:";
  let hostAndPath: string;

  if (/^https?:\/\//i.test(base)) {
    scheme = /^https:/i.test(base) ? "wss:" : "ws:";
    hostAndPath = base.replace(/^https?:\/\//i, "");
  } else if (base.startsWith("/")) {
    hostAndPath = location.host + base;
  } else {
    hostAndPath = location.host + "/api";
  }

  const cleanPath = path.replace(/^\/+/, "");
  return `${scheme}//${hostAndPath}/raffles/${encodeURIComponent(
    raffleId
  )}/${cleanPath}?token=${encodeURIComponent(token)}`;
}
