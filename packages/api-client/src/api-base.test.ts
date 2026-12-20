import { afterEach, expect, it, vi } from "vitest";
import { configureAPI, publicationURL } from "./index";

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
