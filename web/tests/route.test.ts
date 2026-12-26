import { expect, test } from "vitest";
import { href, parseRoute } from "../src/lib/route";

test("a link leads back to its screen and arguments", () => {
  expect(href("review")).toBe("#review");
  const id = "skills/src-a/na me#1%";
  expect(parseRoute(href("review", id))).toEqual({ screen: "review", args: [id] });
  expect(parseRoute(href("install", "files", "claude"))).toEqual({ screen: "install", args: ["files", "claude"] });
});

test("an empty, unknown or damaged address opens the components", () => {
  for (const hash of ["", "#", "#nowhere", "#k=secret", "#constructor", "#__proto__/x"]) expect(parseRoute(hash).screen).toBe("components");
  expect(parseRoute("#review/%E0%A4%A")).toEqual({ screen: "review", args: [] });
});

test("the names of earlier versions still lead somewhere sensible", () => {
  expect(parseRoute("#files")).toEqual({ screen: "install", args: ["files"] });
  expect(parseRoute("#status")).toEqual({ screen: "install", args: [] });
  expect(parseRoute("#plan")).toEqual({ screen: "install", args: [] });
});
