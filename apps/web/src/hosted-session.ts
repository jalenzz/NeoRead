export type HostedSession = {
  token: string;
  apiBase: string;
};

/** Token and API host for a page: injected mygo host first, then hash, then session. */
export function readHostedSession(
  host: Window["neoreadHost"] | undefined,
  hash: string,
  stored: string | null,
): HostedSession {
  return {
    token:
      host?.token ||
      new URLSearchParams(hash.startsWith("#") ? hash.slice(1) : hash).get(
        "token",
      ) ||
      stored ||
      "",
    apiBase: host?.apiBase || "",
  };
}
