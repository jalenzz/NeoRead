import { afterEach, expect, it, vi } from "vitest";
import { api, configureAPI, publicationURL } from "./index";

afterEach(() => {
  configureAPI("");
  vi.unstubAllGlobals();
});

it("keeps publication URLs relative until a host is configured", () => {
  configureAPI("pub-token");
  expect(publicationURL("doc", "original.pdf")).toBe(
    "/pub/pub-token/doc/original.pdf",
  );
});

it("prefixes publication URLs with the configured loopback host", () => {
  configureAPI("pub-token", "http://127.0.0.1:17840");
  expect(publicationURL("doc", "original.pdf")).toBe(
    "http://127.0.0.1:17840/pub/pub-token/doc/original.pdf",
  );
});

it("sends document list requests to the loopback host with the injected token", async () => {
  const fetch = vi.fn(async (_request: Request) => Response.json([]));
  vi.stubGlobal("fetch", fetch);
  configureAPI("hosted-token", "http://127.0.0.1:17840");
  await api.documents();
  expect(fetch).toHaveBeenCalledOnce();
  const request = fetch.mock.calls[0]![0];
  expect(request.url).toBe("http://127.0.0.1:17840/api/documents");
  expect(request.headers.get("Authorization")).toBe("Bearer hosted-token");
});
