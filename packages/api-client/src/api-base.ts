let apiBase = "";

export function setAPIBase(base: string) {
  apiBase = base.replace(/\/$/, "");
}

export function apiBaseURL() {
  return apiBase;
}

/** Resolve a loopback API or publication path against the configured host. */
export function apiURL(path: string) {
  if (!apiBase || !path.startsWith("/")) return path;
  return apiBase + path;
}
