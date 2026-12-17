// normalizeTag is a tag as the server stores it: lowercase, without '#'; null unless
// it is letters, digits, '_' and '-'.
export function normalizeTag(input: string): string | null {
  const tag = input.trim().replace(/^#/, "").toLowerCase();
  return /^[\p{L}\p{N}_-]+$/u.test(tag) ? tag : null;
}
