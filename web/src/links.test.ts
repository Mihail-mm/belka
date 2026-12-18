import { describe, expect, it } from "vitest";
import { splitLinks } from "./links";

describe("splitLinks", () => {
  it("finds links in text", () => {
    expect(splitLinks("see https://example.com/a?b=1 and http://x.org")).toEqual([
      { text: "see " },
      { text: "https://example.com/a?b=1", url: "https://example.com/a?b=1" },
      { text: " and " },
      { text: "http://x.org", url: "http://x.org" },
    ]);
  });

  it("leaves sentence punctuation and brackets out", () => {
    expect(splitLinks("(https://example.com/page).")).toEqual([
      { text: "(" },
      { text: "https://example.com/page", url: "https://example.com/page" },
      { text: ")." },
    ]);
  });

  it("keeps text without links whole", () => {
    expect(splitLinks("buy milk\nexample.com")).toEqual([{ text: "buy milk\nexample.com" }]);
    expect(splitLinks("")).toEqual([]);
  });
});
