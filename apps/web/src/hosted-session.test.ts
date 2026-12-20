import { expect, it } from "vitest";
import { readHostedSession } from "./hosted-session";

it("uses the injected mygo token and loopback API instead of the hash", () => {
  expect(
    readHostedSession(
      { token: "injected-token", apiBase: "http://127.0.0.1:52363" },
      "#token=hash-token",
      "stored-token",
    ),
  ).toEqual({
    token: "injected-token",
    apiBase: "http://127.0.0.1:52363",
  });
});

it("keeps the hash token when the page is not hosted by mygo", () => {
  expect(
    readHostedSession(undefined, "#token=hash-token", "stored-token"),
  ).toEqual({
    token: "hash-token",
    apiBase: "",
  });
});

it("falls back to the stored session token", () => {
  expect(readHostedSession(undefined, "", "stored-token")).toEqual({
    token: "stored-token",
    apiBase: "",
  });
});
