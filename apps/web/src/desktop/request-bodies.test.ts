// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest";

const realFetch = window.fetch;
let sent: { url: string; init?: RequestInit }[] = [];

beforeEach(async () => {
  sent = [];
  window.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    sent.push({
      url: String(input instanceof Request ? input.url : input),
      init,
    });
    return new Response("ok");
  }) as typeof fetch;
  vi.resetModules();
  const { installRequestBodies } = await import("./request-bodies");
  installRequestBodies();
});

afterEach(() => {
  window.fetch = realFetch;
});

test("encodes same-origin multipart bodies with their boundary", async () => {
  const form = new FormData();
  // jsdom's File does not cross into Node's encoder; the live macOS test
  // uploads real files.
  form.append("library", "papers");
  await fetch("/api/documents", { method: "POST", body: form });
  const { init } = sent[0];
  expect(init?.body).toBeInstanceOf(ArrayBuffer);
  const type = new Headers(init?.headers).get("Content-Type") || "";
  expect(type).toMatch(/^multipart\/form-data; boundary=/);
  const text = new TextDecoder().decode(init?.body as ArrayBuffer);
  expect(text).toContain('name="library"');
  expect(text).toContain("papers");
});

test("keeps an explicit content type for blob bodies", async () => {
  const jpeg = new Blob([new Uint8Array([0xff, 0xd8])], { type: "image/jpeg" });
  await fetch("/api/documents/d1/cover", {
    method: "PUT",
    headers: { "Content-Type": "image/jpeg" },
    body: jpeg,
  });
  const { init } = sent[0];
  expect(new Uint8Array(init?.body as ArrayBuffer)).toEqual(
    new Uint8Array([0xff, 0xd8]),
  );
  expect(new Headers(init?.headers).get("Content-Type")).toBe("image/jpeg");
});

test("leaves other origins and plain bodies alone", async () => {
  const blob = new Blob(["x"]);
  await fetch("https://example.com/upload", { method: "POST", body: blob });
  await fetch("/api/settings", { method: "PUT", body: "{}" });
  expect(sent[0].init?.body).toBe(blob);
  expect(sent[1].init?.body).toBe("{}");
});
