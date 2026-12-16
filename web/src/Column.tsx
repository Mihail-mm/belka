import { useDroppable } from "@dnd-kit/core";
import type { Board } from "./api";
import type { Placed } from "./Board";
import { CardView } from "./CardView";
import { useEnv } from "./env";
import { groupByContext, type Column } from "./moves";

interface Props {
  column: Column;
  board: Board;
  onOpen: (placed: Placed) => void;
  onComplete: (placed: Placed) => void;
}

export function ColumnView({ column, board, onOpen, onComplete }: Props) {
  const { t } = useEnv();
  const { setNodeRef, isOver } = useDroppable({ id: column });
  const [title, subtitle] = t.columns[column as keyof typeof t.columns];
  const count = column === "projects" ? board.projects.length : board.lists[column as keyof Board["lists"]].cards.length;

  return (
    <section ref={setNodeRef} className={`column ${isOver ? "over" : ""}`}>
      <header>
        <span className={`dot dot-${column}`} />
        <div>
          <h2>{title}</h2>
          <p>{subtitle}</p>
        </div>
        <span className="count">{count}</span>
      </header>
      <div className="cards">
        <ColumnBody column={column} board={board} onOpen={onOpen} onComplete={onComplete} />
      </div>
    </section>
  );
}

function ColumnBody({ column, board, onOpen, onComplete }: Props) {
  const { t } = useEnv();
  if (column === "projects") {
    if (board.projects.length === 0) return <DropHint />;
    return board.projects.map((p) => (
      <div key={p.id} className="project">
        <div className="content">{p.title}</div>
        <div className={`meta ${p.next_actions === 0 ? "warn" : ""}`}>
          {p.next_actions === 0 ? `⚠ ${t.noNextAction}` : t.nextActions(p.next_actions)}
        </div>
      </div>
    ));
  }
  if (column === "trash") return null;

  const { cards, more } = board.lists[column];
  if (cards.length === 0) return <DropHint />;
  const card = (c: (typeof cards)[number]) => (
    <CardView key={c.id} placed={{ card: c, list: column }} onOpen={onOpen} onComplete={onComplete} />
  );
  return (
    <>
      {column === "next"
        ? groupByContext(cards).map((g) => (
            <div key={g.name} className="group">
              <h3>{g.name}</h3>
              {g.cards.map(card)}
            </div>
          ))
        : cards.map(card)}
      {more && <p className="more">{t.more}</p>}
    </>
  );
}

function DropHint() {
  const { t } = useEnv();
  return <div className="drop-hint">{t.dropHere}</div>;
}

// TrashZone appears while a card is dragged.
export function TrashZone() {
  const { t } = useEnv();
  const { setNodeRef, isOver } = useDroppable({ id: "trash" });
  return (
    <div ref={setNodeRef} className={`trash-zone ${isOver ? "over" : ""}`}>
      🗑 {t.trash}
    </div>
  );
}
