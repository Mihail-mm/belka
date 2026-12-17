import { describe, expect, it } from "vitest";
import { normalizeTag } from "./tags";

describe("normalizeTag", () => {
  it("lowercases and drops the #", () => {
    expect(normalizeTag(" #Поездка ")).toBe("поездка");
    expect(normalizeTag("to-do_2")).toBe("to-do_2");
  });

  it("refuses what the server refuses", () => {
    for (const bad of ["", "#", "two words", "a,b", "a.b"]) expect(normalizeTag(bad)).toBeNull();
  });
});
