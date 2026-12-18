import { useCallback, useEffect, useState } from "react";
import { api, type Card } from "./api";
import type { Shown } from "./Board";
import { CardDialog } from "./CardDialog";
import { CardView } from "./CardView";
import { useEnv } from "./env";

interface Props {
  tagOptions: string[];
  propertyOptions: Record<string, string[]>;
  onClose: () => void;
  onRestored: () => void;
  onError: (err: unknown) => void;
}

// Trash shows the trashed cards, the latest first, as cards of the board: a card
// opens, and from there goes back to the Inbox or is deleted for good.
export function Trash({ tagOptions, propertyOptions, onClose, onRestored, onError }: Props) {
  const { t } = useEnv();
  const [cards, setCards] = useState<Card[] | null>(null);
  const [more, setMore] = useState(false);
  const [pages, setPages] = useState(1);
  const [opened, setOpened] = useState<Shown | null>(null);

  // Every shown page is loaded again, so an edited card shows its changes.
  const load = useCallback(async () => {
    const loaded: Card[] = [];
    let hasMore = false;
    for (let page = 0; page < pages; page++) {
      const r = await api.trash(page);
      loaded.push(...r.cards);
      hasMore = r.more;
    }
    setCards(loaded);
    setMore(hasMore);
  }, [pages]);

  useEffect(() => {
    load().catch(onError);
  }, [load, onError]);

  const leave = (id: string) => {
    setOpened(null);
    setCards((cs) => cs && cs.filter((c) => c.id !== id));
  };
  const restore = (id: string) =>
    api.restore(id).then(() => {
      leave(id);
      onRestored();
    }, onError);
  const remove = (id: string) => api.deleteForever(id).then(() => leave(id), onError);

  // The card dialog is a sibling, not a child: a click on its backdrop closes only it.
  return (
    <>
      <div className="backdrop" onClick={onClose}>
        <div className="dialog trash" onClick={(e) => e.stopPropagation()}>
          <button className="close" onClick={onClose} aria-label={t.close}>
            ×
          </button>
          <h2>🗑 {t.trash}</h2>
          {cards?.length === 0 && <p className="muted">{t.trashEmpty}</p>}
          <div className="trash-cards">
            {cards?.map((card) => (
              <CardView key={card.id} placed={{ card, list: "trash" }} onOpen={setOpened} />
            ))}
          </div>
          {more && <button onClick={() => setPages((p) => p + 1)}>{t.showMore}</button>}
        </div>
      </div>
      {opened && (
        <CardDialog
          placed={opened}
          tagOptions={tagOptions}
          propertyOptions={propertyOptions}
          actions={<TrashActions onRestore={() => restore(opened.card.id)} onDelete={() => remove(opened.card.id)} />}
          onClose={() => {
            setOpened(null);
            load().catch(onError);
          }}
          onError={onError}
        />
      )}
    </>
  );
}

function TrashActions({ onRestore, onDelete }: { onRestore: () => void; onDelete: () => void }) {
  const { t } = useEnv();
  const [confirming, setConfirming] = useState(false);
  if (confirming) {
    return (
      <div className="move-to">
        <span>{t.deleteForeverQuestion}</span>
        <button className="danger" onClick={onDelete}>
          ✕ {t.deleteForever}
        </button>
        <button onClick={() => setConfirming(false)}>{t.cancel}</button>
      </div>
    );
  }
  return (
    <div className="move-to">
      <button className="primary" onClick={onRestore}>
        ↩ {t.restore}
      </button>
      <button onClick={() => setConfirming(true)}>✕ {t.deleteForever}</button>
    </div>
  );
}
