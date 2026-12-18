import { describe, expect, it } from "vitest";
import { canShorten, joinParagraphs, splitTitle } from "./text";

describe("splitTitle", () => {
  it("keeps the first line", () => {
    expect(splitTitle("Call the bank\nask about the card\nand the loan")).toEqual({
      title: "Call the bank",
      rest: "ask about the card\nand the loan",
    });
  });

  it("keeps the first sentence of a long line", () => {
    const text = "Позвонить в банк. Спросить про карту, про кредит, про перевыпуск и про то, почему списали комиссию";
    expect(splitTitle(text)).toEqual({
      title: "Позвонить в банк.",
      rest: "Спросить про карту, про кредит, про перевыпуск и про то, почему списали комиссию",
    });
  });

  it("leaves a short line alone", () => {
    expect(splitTitle(" Buy milk. Two bottles ")).toEqual({ title: "Buy milk. Two bottles", rest: "" });
    expect(canShorten("Buy milk")).toBe(false);
    expect(canShorten("Buy milk\ntwo bottles")).toBe(true);
  });

  it("leaves a long line without sentences alone", () => {
    const text = "a".repeat(100);
    expect(splitTitle(text)).toEqual({ title: text, rest: "" });
  });
});

describe("joinParagraphs", () => {
  it("skips empty parts", () => {
    expect(joinParagraphs(" rest ", "", "old")).toBe("rest\n\nold");
  });
});
