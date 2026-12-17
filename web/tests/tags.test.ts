import { expect, test } from "vitest";
import type { Component } from "../src/api/types";
import { byTag, matchesTag, parseTags, untagged } from "../src/lib/tags";

const c = (...tags: string[]) => ({ tags }) as unknown as Component;

test("typed tags take the form the server stores", () => {
  expect(parseTags(" Writing,planning,, writing ")).toEqual(["planning", "writing"]);
  expect(parseTags(" , ")).toEqual([]);
});

test("the filter keeps all, one tag, or the components without tags", () => {
  const all = [c("a", "b"), c("b"), c()];
  const kept = (tag: string) => all.map((x) => matchesTag(x, tag));
  expect(kept("")).toEqual([true, true, true]);
  expect(kept("b")).toEqual([true, true, false]);
  expect(kept(untagged)).toEqual([false, false, true]);
  expect(byTag(all)).toEqual([["a", 1], ["b", 2]]);
});
