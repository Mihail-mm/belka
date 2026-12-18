import { useEffect, useState } from "react";
import { api, type Card } from "./api";
import { formatDay } from "./dates";
import { useEnv } from "./env";

interface Props {
  onClose: () => void;
  onRestored: () => void;
  onError: (err: unknown) => void;
}

// Trash lists the trashed cards, the latest first: each can go back to the Inbox
// or be deleted for good.
export function Trash({ onClose, onRestored, onError }: Props) {
  const { t } = useEnv();
  const [cards, setCards] = useState<Card[] | null>(null);
  const [more, setMore] = useState(false);
  const [page, setPage] = useState(0);

  useEffect(() => {
    api.trash(page).then((r) => {
      setCards((cs) => (page === 0 ? r.cards : [...(cs ?? []), ...r.cards]));
      setMore(r.more);
    }, onError);
  }, [page, onError]);

  const drop = (id: string) => setCards((cs) => cs && cs.filter((c) => c.id !== id));
  const restore = (id: string) =>
    api.restore(id).then(() => {
      drop(id);
      onRestored();
    }, onError);
  const remove = (id: string) => api.deleteForever(id).then(() => drop(id), onError);

  return (
    <div className="backdrop" onClick={onClose}>
      <div className="dialog trash" onClick={(e) => e.stopPropagation()}>
        <button className="close" onClick={onClose} aria-label={t.close}>
          ×
        </button>
        <h2>🗑 {t.trash}</h2>
        {cards?.length === 0 && <p className="muted">{t.trashEmpty}</p>}
        {cards?.map((c) => (
          <TrashedCard key={c.id} card={c} onRestore={() => restore(c.id)} onDelete={() => remove(c.id)} />
        ))}
        {more && <button onClick={() => setPage((p) => p + 1)}>{t.showMore}</button>}
      </div>
    </div>
  );
}

function TrashedCard({ card, onRestore, onDelete }: { card: Card; onRestore: () => void; onDelete: () => void }) {
  const { t, locale, tz } = useEnv();
  const [confirming, setConfirming] = useState(false);
  return (
    <article className="trashed">
      <div className="trashed-text">
        <span>{card.content || "…"}</span>
        {card.trashed_at && <span className="muted">{formatDay(new Date(card.trashed_at), locale, tz, new Date())}</span>}
      </div>
      {confirming ? (
        <span className="trashed-actions">
          {t.deleteForeverQuestion}
          <button className="link danger" onClick={onDelete}>
            {t.yes}
          </button>
          <button className="link" onClick={() => setConfirming(false)}>
            {t.cancel}
          </button>
        </span>
      ) : (
        <span className="trashed-actions">
          <button className="link" onClick={onRestore}>
            ↩ {t.restore}
          </button>
          <button className="link" onClick={() => setConfirming(true)}>
            ✕ {t.deleteForever}
          </button>
        </span>
      )}
    </article>
  );
}
