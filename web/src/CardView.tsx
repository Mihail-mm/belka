import { useDraggable } from "@dnd-kit/core";
import type { Placed } from "./Board";
import { dayPassed, formatDay, formatDue, isOverdue } from "./dates";
import { useEnv } from "./env";

interface Props {
  placed: Placed;
  onOpen?: (placed: Placed) => void;
  onComplete?: (placed: Placed) => void;
  overlay?: boolean; // the copy that follows the pointer while dragging
}

export function CardView({ placed, onOpen, onComplete, overlay }: Props) {
  const { card } = placed;
  const { t } = useEnv();
  const { setNodeRef, attributes, listeners, isDragging } = useDraggable({
    id: card.id,
    data: placed,
    disabled: card.read_only || overlay,
  });
  const now = new Date();
  const cover = card.cover && (card.cover.kind === "photo" ? card.cover.url : card.cover.thumb_url);

  return (
    <article
      ref={setNodeRef}
      {...attributes}
      {...listeners}
      className={`card ${isDragging ? "dragging" : ""} ${overlay ? "overlay" : ""} ${card.read_only ? "read-only" : ""}`}
      onClick={() => onOpen?.(placed)}
    >
      {cover && <img className="cover" src={cover} alt="" loading="lazy" />}
      {card.cover && !cover && <div className="cover-placeholder">🎬</div>}
      <div className="content">{card.content || "…"}</div>
      {card.tags.length > 0 && (
        <div className="tags">
          {card.tags.map((tag) => (
            <span className="tag" key={tag}>
              #{tag}
            </span>
          ))}
        </div>
      )}
      <Meta placed={placed} now={now} />
      <footer>
        {card.comments > 0 && <span title={t.comments}>💬 {card.comments}</span>}
        {card.meeting_url && (
          // Neither a drag nor the card dialog: the link opens the call.
          <a
            href={card.meeting_url}
            target="_blank"
            rel="noreferrer"
            onPointerDown={(e) => e.stopPropagation()}
            onClick={(e) => e.stopPropagation()}
          >
            🎥 {t.joinCall}
          </a>
        )}
        {card.read_only && <span className="muted">{t.readOnly}</span>}
        {!card.read_only && onComplete && (
          <button
            className="check"
            title={t.done}
            onClick={(e) => {
              e.stopPropagation();
              onComplete(placed);
            }}
          >
            ✓
          </button>
        )}
      </footer>
    </article>
  );
}

function Meta({ placed: { card, list }, now }: { placed: Placed; now: Date }) {
  const { t, locale, tz } = useEnv();
  if (list === "calendar" && card.due_at) {
    return (
      <div className={`meta ${isOverdue(card, tz, now) ? "warn" : ""}`}>
        {isOverdue(card, tz, now) && "⚠ "}🗓 {formatDue(card, locale, tz, now)}
      </div>
    );
  }
  if (list === "waiting" && card.waiting_for) {
    const late = dayPassed(card.waiting_expected_at, tz, now);
    return (
      <div className={`meta ${late ? "warn" : ""}`}>
        {late && "⚠ "}⏳ {t.waitingFor} {card.waiting_for}
        {card.waiting_since && ` · ${t.since} ${formatDay(new Date(card.waiting_since), locale, tz, now)}`}
        {card.waiting_expected_at && ` · ${t.expected} ${formatDay(new Date(card.waiting_expected_at), locale, tz, now)}`}
      </div>
    );
  }
  if (list === "next" && card.project_title) return <div className="meta">📁 {card.project_title}</div>;
  return null;
}
