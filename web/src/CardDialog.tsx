import { useEffect, useState, type ReactNode } from "react";
import { api, type Item, type Media, type Property as CardProperty, type Recurrence } from "./api";
import type { Placed, Shown } from "./Board";
import { dayPassed, formatDay, formatDue, isOverdue } from "./dates";
import { useEnv } from "./env";
import { CustomProperties, TagsEditor } from "./CardLabels";
import { CardText } from "./CardText";
import { Linked } from "./Linked";
import { Comments } from "./Comments";
import { columns, type Column } from "./moves";

interface Props {
  placed: Shown;
  tagOptions: string[];
  propertyOptions: Record<string, string[]>;
  actions: ReactNode; // what can be done with the card where it is: move it, or restore it from the trash
  onClose: () => void;
  onError: (err: unknown) => void;
}

export function CardDialog({ placed, tagOptions, propertyOptions, actions, onClose, onError }: Props) {
  const { t } = useEnv();
  const [item, setItem] = useState<Item | null>(null);
  const [sent, setSent] = useState(false);

  useEffect(() => {
    api.item(placed.card.id).then(setItem, onError);
  }, [placed.card.id, onError]);

  const setTags = (tags: string[]) =>
    api.setTags(placed.card.id, tags).then((r) => setItem((it) => it && { ...it, tags: r.tags }), onError);
  const setProperties = (properties: CardProperty[]) =>
    api
      .setProperties(placed.card.id, properties)
      .then((r) => setItem((it) => it && { ...it, properties: r.properties }), onError);

  const [recurrence, setRecurrence] = useState<Recurrence | "">(placed.card.recurrence ?? "");
  const changeRecurrence = (rule: Recurrence | "") =>
    api.setRecurrence(placed.card.id, rule).then(() => setRecurrence(rule), onError);

  const openInTelegram = () => api.sendMedia(placed.card.id).then(() => setSent(true), onError);

  return (
    <div className="backdrop" onClick={onClose}>
      <div className="dialog card-dialog" onClick={(e) => e.stopPropagation()}>
        <button className="close" onClick={onClose} aria-label={t.close}>
          ×
        </button>
        {item ? (
          <CardText
            item={item}
            readOnly={placed.card.read_only}
            onSaved={(content, description) => setItem((it) => it && { ...it, content, description })}
            onError={onError}
          />
        ) : (
          <h2 className="title">{placed.card.content || "…"}</h2>
        )}
        <section>
          <h3>{t.props.title}</h3>
          <Properties placed={placed} item={item} />
          {item && (
            <>
              <dl className="props">
                {placed.list === "calendar" && !placed.card.read_only && (
                  <Property
                    icon="↻"
                    label={t.repeat}
                    value={
                      <select value={recurrence} onChange={(e) => void changeRecurrence(e.target.value as Recurrence | "")}>
                        <option value="">{t.once}</option>
                        {Object.entries(t.frequency).map(([rule, label]) => (
                          <option key={rule} value={rule}>
                            {label}
                          </option>
                        ))}
                      </select>
                    }
                  />
                )}
                <Property icon="#" label={t.props.tags} value={<TagsEditor tags={item.tags} options={tagOptions} onChange={setTags} />} />
              </dl>
              <CustomProperties properties={item.properties} options={propertyOptions} onChange={setProperties} />
            </>
          )}
        </section>
        {item && item.media.length > 0 && (
          <div className="gallery">
            {item.media.map((m) => (
              <MediaView key={m.url} media={m} onOpenInTelegram={openInTelegram} />
            ))}
          </div>
        )}
        {sent && <p className="muted">{t.sentToTelegram}</p>}
        {item && <Comments itemId={item.id} initial={item.comments} onError={onError} />}
        {actions}
      </div>
    </div>
  );
}

// MoveActions moves a board card to another list or completes it.
export function MoveActions({ placed, onMove, onComplete }: { placed: Placed; onMove: (target: Column) => void; onComplete: () => void }) {
  const { t } = useEnv();
  if (placed.card.read_only) return null;
  return (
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
  );
}

// Properties lists what the card is filed under, one row per field that is set.
function Properties({ placed: { card, list }, item }: { placed: Shown; item: Item | null }) {
  const { t, locale, tz } = useEnv();
  const now = new Date();
  const day = (iso: string) => formatDay(new Date(iso), locale, tz, now);
  const overdue = isOverdue(card, tz, now);
  const late = dayPassed(card.waiting_expected_at, tz, now);
  return (
    <dl className="props">
      <Property icon="≡" label={t.props.list} value={list === "trash" ? `🗑 ${t.trash}` : t.columns[list][0]} />
      {card.trashed_at && <Property icon="🗑" label={t.props.trashedAt} value={day(card.trashed_at)} />}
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
      {item?.meeting_url && (
        <Property
          icon="🎥"
          label={t.props.call}
          value={
            <a href={item.meeting_url} target="_blank" rel="noreferrer">
              {t.joinCall}
            </a>
          }
        />
      )}
      {item?.location && <Property icon="📍" label={t.props.location} value={item.location} />}
      {item?.google_description && (
        <Property icon="¶" label={t.props.googleDescription} value={<span className="description">
              <Linked text={item.google_description} />
            </span>} />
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
