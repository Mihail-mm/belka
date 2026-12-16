import { useEffect, useState } from "react";
import { api, type Item, type Media } from "./api";
import type { Placed } from "./Board";
import { useEnv } from "./env";
import { columns, type Column } from "./moves";

interface Props {
  placed: Placed;
  onClose: () => void;
  onMove: (target: Column) => void;
  onComplete: () => void;
  onError: (err: unknown) => void;
}

export function CardDialog({ placed, onClose, onMove, onComplete, onError }: Props) {
  const { t } = useEnv();
  const [item, setItem] = useState<Item | null>(null);
  const [notes, setNotes] = useState("");
  const [savedNotes, setSavedNotes] = useState("");
  const [sent, setSent] = useState(false);

  useEffect(() => {
    api.item(placed.card.id).then((it) => {
      setItem(it);
      setNotes(it.notes);
      setSavedNotes(it.notes);
    }, onError);
  }, [placed.card.id, onError]);

  const saveNotes = () => {
    if (notes === savedNotes) return;
    api.setNotes(placed.card.id, notes).then(() => setSavedNotes(notes), onError);
  };

  const openInTelegram = () => api.sendMedia(placed.card.id).then(() => setSent(true), onError);

  return (
    <div className="backdrop" onClick={onClose}>
      <div className="dialog card-dialog" onClick={(e) => e.stopPropagation()}>
        <button className="close" onClick={onClose} aria-label={t.close}>
          ×
        </button>
        <h2 className="title">{placed.card.content || "…"}</h2>
        {item && item.media.length > 0 && (
          <div className="gallery">
            {item.media.map((m) => (
              <MediaView key={m.url} media={m} onOpenInTelegram={openInTelegram} />
            ))}
          </div>
        )}
        {sent && <p className="muted">{t.sentToTelegram}</p>}
        {item?.forward_from && (
          <p className="forward">
            ↪ {t.forwardedFrom} {item.forward_from}
            {item.forward_url && (
              <>
                {" · "}
                <a href={item.forward_url} target="_blank" rel="noreferrer">
                  {item.forward_url}
                </a>
              </>
            )}
          </p>
        )}
        <label className="notes">
          {t.notes} {notes !== savedNotes ? "" : savedNotes && <span className="muted">· {t.saved}</span>}
          <textarea
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            onBlur={saveNotes}
            placeholder={t.notesPlaceholder}
            rows={5}
          />
        </label>
        {!placed.card.read_only && (
          <>
            <div className="move-to">
              <span className="muted">{t.moveTo}</span>
              {[...columns, "trash" as const]
                .filter((c) => c !== placed.list)
                .map((c) => (
                  <button key={c} onClick={() => onMove(c)}>
                    {c === "trash" ? `🗑 ${t.trash}` : t.columns[c][0]}
                  </button>
                ))}
            </div>
            <button className="primary" onClick={onComplete}>
              ✓ {t.done}
            </button>
          </>
        )}
      </div>
    </div>
  );
}

// MediaView shows a photo or plays a video. A video Telegram will not hand to the
// bot (over 20 MB) fails to load: its thumbnail and "Open in Telegram" are shown.
function MediaView({ media, onOpenInTelegram }: { media: Media; onOpenInTelegram: () => void }) {
  const { t } = useEnv();
  const [failed, setFailed] = useState(false);
  if (media.kind === "photo") {
    return (
      <a href={media.url} target="_blank" rel="noreferrer">
        <img src={media.url} alt="" />
      </a>
    );
  }
  if (failed) {
    return (
      <div className="video-unavailable">
        {media.thumb_url && <img src={media.thumb_url} alt="" />}
        <p>{t.videoUnavailable}</p>
        <button onClick={onOpenInTelegram}>{t.openInTelegram}</button>
      </div>
    );
  }
  return <video src={media.url} poster={media.thumb_url ?? undefined} controls preload="metadata" onError={() => setFailed(true)} />;
}
