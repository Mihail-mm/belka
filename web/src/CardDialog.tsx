import { useEffect, useState, type ReactNode } from "react";
import { api, type Item, type Media } from "./api";
import type { Placed } from "./Board";
import { dayPassed, formatDay, formatDue, isOverdue } from "./dates";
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
        <section>
          <h3>{t.props.title}</h3>
          <Properties placed={placed} item={item} />
        </section>
        {item && item.media.length > 0 && (
          <div className="gallery">
            {item.media.map((m) => (
              <MediaView key={m.url} media={m} onOpenInTelegram={openInTelegram} />
            ))}
          </div>
        )}
        {sent && <p className="muted">{t.sentToTelegram}</p>}
        <section className="notes">
          <h3>
            {t.notes} {notes !== savedNotes ? "" : savedNotes && <span className="muted">· {t.saved}</span>}
          </h3>
          <textarea
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            onBlur={saveNotes}
            placeholder={t.notesPlaceholder}
            aria-label={t.notes}
            rows={6}
          />
        </section>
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

// Properties lists what the card is filed under, one row per field that is set.
function Properties({ placed: { card, list }, item }: { placed: Placed; item: Item | null }) {
  const { t, locale, tz } = useEnv();
  const now = new Date();
  const day = (iso: string) => formatDay(new Date(iso), locale, tz, now);
  const overdue = isOverdue(card, tz, now);
  const late = dayPassed(card.waiting_expected_at, tz, now);
  return (
    <dl className="props">
      <Property icon="≡" label={t.props.list} value={t.columns[list][0]} />
      {card.context_name && <Property icon="@" label={t.props.context} value={card.context_name} />}
      {card.project_title && <Property icon="◈" label={t.props.project} value={card.project_title} />}
      {card.due_at && (
        <Property icon="▦" label={t.props.due} warn={overdue} value={`${overdue ? "⚠ " : ""}${formatDue(card, locale, tz, now)}`} />
      )}
      {card.waiting_for && <Property icon="⧖" label={t.props.waitingFor} value={card.waiting_for} />}
      {card.waiting_since && <Property icon="◷" label={t.props.waitingSince} value={day(card.waiting_since)} />}
      {card.waiting_expected_at && (
        <Property icon="◷" label={t.props.expected} warn={late} value={`${late ? "⚠ " : ""}${day(card.waiting_expected_at)}`} />
      )}
      {card.read_only && <Property icon="↪" label={t.props.source} value={t.readOnly} />}
      {item?.forward_from && (
        <Property
          icon="↪"
          label={t.props.source}
          value={
            item.forward_url ? (
              <a href={item.forward_url} target="_blank" rel="noreferrer">
                {item.forward_from}
              </a>
            ) : (
              item.forward_from
            )
          }
        />
      )}
    </dl>
  );
}

function Property({ icon, label, value, warn }: { icon: string; label: string; value: ReactNode; warn?: boolean }) {
  return (
    <div className="prop">
      <dt>
        <span className="prop-icon">{icon}</span>
        {label}
      </dt>
      <dd className={warn ? "warn" : undefined}>{value}</dd>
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
