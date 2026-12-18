// A title longer than this is worth shortening.
export const longTitle = 80;

// splitTitle proposes a short title for a long text: its first line, or the first
// sentence of a long first line. The rest goes to the description.
export function splitTitle(text: string): { title: string; rest: string } {
  const trimmed = text.trim();
  const newline = trimmed.indexOf("\n");
  let cut = newline === -1 ? trimmed.length : newline;
  if (cut > longTitle) {
    const sentence = /[.!?…](\s|$)/u.exec(trimmed.slice(0, cut));
    if (sentence && sentence.index > 0) cut = sentence.index + 1;
  }
  return { title: trimmed.slice(0, cut).trim(), rest: trimmed.slice(cut).trim() };
}

// canShorten reports whether splitTitle would make the title shorter.
export function canShorten(title: string): boolean {
  return splitTitle(title).rest !== "";
}

export function joinParagraphs(...parts: string[]): string {
  return parts
    .map((p) => p.trim())
    .filter((p) => p !== "")
    .join("\n\n");
}
