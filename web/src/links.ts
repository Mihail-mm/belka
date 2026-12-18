// A link in free text: http(s) up to the next space. Punctuation that ends a sentence
// or closes a bracket after it is not part of the link.
const linkPattern = /https?:\/\/[^\s<>"«»]+/giu;
const trailing = /[.,;:!?)\]}'…]+$/u;

export type TextPart = { text: string; url?: string };

// splitLinks cuts text into plain parts and links, in order.
export function splitLinks(text: string): TextPart[] {
  const parts: TextPart[] = [];
  let last = 0;
  for (const m of text.matchAll(linkPattern)) {
    const url = m[0].replace(trailing, "");
    if (m.index > last) parts.push({ text: text.slice(last, m.index) });
    parts.push({ text: url, url });
    last = m.index + url.length;
  }
  if (last < text.length) parts.push({ text: text.slice(last) });
  return parts;
}
