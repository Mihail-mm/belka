import {
  DndContext,
  DragOverlay,
  MouseSensor,
  TouchSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from "@dnd-kit/core";
import { useCallback, useEffect, useState } from "react";
import { ApiError, api, type Board, type Card, type Decision, type ListName } from "./api";
import { CardDialog, MoveActions } from "./CardDialog";
import { Trash } from "./Trash";
import { CardView } from "./CardView";
import { FilterBar } from "./FilterBar";
import { fromQuery, isFiltered, toQuery, type Filters } from "./filters";
import { ColumnView, TrashZone } from "./Column";
import { useEnv } from "./env";
import { MoveDialog } from "./MoveDialog";
import { columns, completedByMove, directDecision, needsAnswers, type Column } from "./moves";

// Placed is a card with the list it is in.
export interface Placed {
  card: Card;
  list: ListName;
}

// Shown is a card on the board or in the trash.
export interface Shown {
  card: Card;
  list: ListName | "trash";
}

export function BoardView({ googleCalendar, onSignedOut }: { googleCalendar: boolean; onSignedOut: () => void }) {
  const { t } = useEnv();
  const [board, setBoard] = useState<Board | null>(null);
  const [error, setError] = useState("");
  const [dragged, setDragged] = useState<Placed | null>(null);
  const [opened, setOpened] = useState<Placed | null>(null);
  const [asking, setAsking] = useState<{ placed: Placed; target: "next" | "waiting" | "calendar" | "projects" } | null>(null);
  const [filters, setFilters] = useState<Filters>(() => fromQuery(window.location.search));
  const [showFilters, setShowFilters] = useState(() => isFiltered(filters));
  const [syncing, setSyncing] = useState(false);
  const [showTrash, setShowTrash] = useState(false);

  // A click opens the card; a drag starts only after the pointer moves, and on a
  // touch screen after a long press, so the columns still scroll.
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 8 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 300, tolerance: 8 } }),
  );

  const report = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) {
        onSignedOut();
        return;
      }
      const code = err instanceof ApiError ? err.code : "internal";
      setError(t.errors[code] ?? t.errors.internal);
    },
    [onSignedOut, t],
  );

  const query = toQuery(filters);
  const reload = useCallback(() => api.board(query).then(setBoard, report), [query, report]);

  // The filters live in the address, so a filtered board survives a reload; the hash
  // is kept, as Telegram passes the Mini App's launch data there.
  useEffect(() => {
    const { pathname, hash } = window.location;
    window.history.replaceState(null, "", pathname + (query ? `?${query}` : "") + hash);
  }, [query]);

  useEffect(() => {
    void reload();
  }, [reload]);

  // run makes a change and shows the board as it is after it; false if it failed.
  const run = async (change: () => Promise<unknown>): Promise<boolean> => {
    setError("");
    let ok = true;
    try {
      await change();
    } catch (err) {
      report(err);
      ok = false;
    }
    await reload();
    return ok;
  };

  const syncCalendar = async () => {
    setSyncing(true);
    await run(api.syncCalendar);
    setSyncing(false);
  };

  const move = (placed: Placed, decision: Decision) => run(() => api.move(placed.card.id, decision));

  // moveTo answers a drop or a "Move to" press: some columns ask a question first.
  const moveTo = (placed: Placed, target: Column) => {
    if (target === placed.list) return;
    if (needsAnswers(target)) {
      setAsking({ placed, target });
      return;
    }
    void move(placed, directDecision(target));
  };

  const complete = (placed: Placed) =>
    run(() =>
      completedByMove(placed.list) ? api.move(placed.card.id, { type: "done_now" }) : api.complete(placed.card.id),
    );

  const onDragStart = (e: DragStartEvent) => setDragged(e.active.data.current as Placed);
  const onDragEnd = (e: DragEndEvent) => {
    setDragged(null);
    if (e.over) moveTo(e.active.data.current as Placed, e.over.id as Column);
  };

  return (
    <div className="board">
      <header className="top">
        <AddBar onAdd={(content) => run(() => api.add(content))} />
        <button className={isFiltered(filters) ? "active" : undefined} onClick={() => setShowFilters((s) => !s)}>
          {t.filters.title}
        </button>
        {googleCalendar && (
          <button title={t.syncGoogleTitle} disabled={syncing} onClick={() => void syncCalendar()}>
            {syncing ? "⟳ …" : t.syncGoogle}
          </button>
        )}
        <button onClick={() => setShowTrash(true)}>🗑 {t.trash}</button>
        <button className="link" onClick={() => api.signOut().finally(onSignedOut)}>
          {t.signOut}
        </button>
      </header>
      {showFilters && board && <FilterBar filters={filters} board={board} onChange={setFilters} />}
      {error && (
        <div className="toast" onClick={() => setError("")}>
          {error}
        </div>
      )}
      <DndContext sensors={sensors} onDragStart={onDragStart} onDragEnd={onDragEnd} onDragCancel={() => setDragged(null)}>
        <div className="columns">
          {board &&
            columns.map((column) => (
              <ColumnView key={column} column={column} board={board} onOpen={setOpened} onComplete={complete} />
            ))}
        </div>
        {dragged && <TrashZone />}
        <DragOverlay dropAnimation={null}>{dragged && <CardView placed={dragged} overlay />}</DragOverlay>
      </DndContext>
      {showTrash && board && (
        <Trash
          tagOptions={board.tags}
          propertyOptions={board.properties}
          onClose={() => setShowTrash(false)}
          onRestored={() => void reload()}
          onError={report}
        />
      )}
      {opened && board && (
        <CardDialog
          placed={opened}
          tagOptions={board.tags}
          propertyOptions={board.properties}
          onClose={() => {
            setOpened(null);
            void reload(); // the comments may have changed
          }}
          actions={
            <MoveActions
              placed={opened}
              onMove={(target) => {
                setOpened(null);
                moveTo(opened, target);
              }}
              onComplete={() => {
                setOpened(null);
                void complete(opened);
              }}
            />
          }
          onError={report}
        />
      )}
      {asking && board && (
        <MoveDialog
          placed={asking.placed}
          target={asking.target}
          contexts={board.contexts}
          onCancel={() => setAsking(null)}
          onMove={(decision) => {
            setAsking(null);
            void move(asking.placed, decision);
          }}
        />
      )}
    </div>
  );
}

function AddBar({ onAdd }: { onAdd: (content: string) => Promise<boolean> }) {
  const { t } = useEnv();
  const [text, setText] = useState("");
  return (
    <form
      className="add-bar"
      onSubmit={(e) => {
        e.preventDefault();
        if (!text.trim()) return;
        void onAdd(text).then((ok) => ok && setText(""));
      }}
    >
      <input value={text} onChange={(e) => setText(e.target.value)} placeholder={t.addPlaceholder} />
      <button type="submit" disabled={!text.trim()}>
        + {t.add}
      </button>
    </form>
  );
}
