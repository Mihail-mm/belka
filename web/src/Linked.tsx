import { splitLinks } from "./links";

// Linked shows text with its links clickable. A click on a link only opens it,
// so it does not also start editing the text it is in.
export function Linked({ text }: { text: string }) {
  return (
    <>
      {splitLinks(text).map((part, i) =>
        part.url ? (
          <a key={i} href={part.url} target="_blank" rel="noreferrer" onClick={(e) => e.stopPropagation()}>
            {part.text}
          </a>
        ) : (
          part.text
        ),
      )}
    </>
  );
}
