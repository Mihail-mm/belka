import { useEffect, useState } from "react";
import type { Board } from "./api";
import { useEnv } from "./env";
import { isFiltered, noFilters, period, type Filters } from "./filters";

interface Props {
  filters: Filters;
  board: Board;
  onChange: (f: Filters) => void;
}

const sources = ["text", "voice", "media", "forwarded", "google"] as const;

// FilterBar narrows the board: a period, the source, context, project, tags,
// properties, what a card has, and a text search.
export function FilterBar({ filters, board, onChange }: Props) {
  const { t, tz } = useEnv();
  const f = filters;
  const set = (patch: Partial<Filters>) => onChange({ ...f, ...patch });
  const preset = (p: "today" | "week" | "month") => set(period(p, new Date(), tz));

  const propOptions = Object.entries(board.properties).flatMap(([key, values]) =>
    values.map((v) => ({ value: `${key}:${v}`, label: `${key}: ${v}` })),
  );

  return (
    <div className="filter-bar">
      <div className="filter-period">
        <select value={f.timeBy} onChange={(e) => set({ timeBy: e.target.value as Filters["timeBy"] })} aria-label={t.filters.timeBy}>
          <option value="created">{t.filters.created}</option>
          <option value="due">{t.filters.due}</option>
        </select>
        <input type="date" value={f.from} max={f.to || undefined} onChange={(e) => set({ from: e.target.value })} aria-label={t.filters.from} />
        <span className="muted">—</span>
        <input type="date" value={f.to} min={f.from || undefined} onChange={(e) => set({ to: e.target.value })} aria-label={t.filters.to} />
        <button className="link" onClick={() => preset("today")}>
          {t.filters.today}
        </button>
        <button className="link" onClick={() => preset("week")}>
          {t.filters.week}
        </button>
        <button className="link" onClick={() => preset("month")}>
          {t.filters.month}
        </button>
      </div>
      <Pick
        label={t.filters.source}
        options={sources.map((s) => ({ value: s, label: t.filters.sources[s] }))}
        chosen={f.sources}
        onChange={(sources) => set({ sources })}
      />
      <Pick
        label={t.filters.context}
        options={board.contexts.map((c) => ({ value: c.id, label: c.name }))}
        chosen={f.contexts}
        onChange={(contexts) => set({ contexts })}
      />
      <Pick
        label={t.filters.project}
        options={board.projects.map((p) => ({ value: p.id, label: p.title }))}
        chosen={f.projects}
        onChange={(projects) => set({ projects })}
      />
      <Pick
        label={t.props.tags}
        options={board.tags.map((tag) => ({ value: tag, label: `#${tag}` }))}
        chosen={f.tags}
        onChange={(tags) => set({ tags })}
      />
      <Pick label={t.filters.properties} options={propOptions} chosen={f.props} onChange={(props) => set({ props })} />
      <Pick
        label={t.filters.has}
        options={[
          { value: "media", label: t.filters.withMedia },
          { value: "comments", label: t.filters.withComments },
        ]}
        chosen={f.has}
        onChange={(has) => set({ has })}
      />
      <Search value={f.q} onChange={(q) => set({ q })} />
      {isFiltered(f) && (
        <button className="link" onClick={() => onChange(noFilters)}>
          × {t.filters.reset}
        </button>
      )}
    </div>
  );
}

interface PickProps {
  label: string;
  options: { value: string; label: string }[];
  chosen: string[];
  onChange: (chosen: string[]) => void;
}

// Pick is a dropdown of checkboxes; any chosen value matches (tags and properties: all).
function Pick({ label, options, chosen, onChange }: PickProps) {
  if (options.length === 0) return null;
  const toggle = (value: string) =>
    onChange(chosen.includes(value) ? chosen.filter((v) => v !== value) : [...chosen, value]);
  return (
    <details className="pick">
      <summary className={chosen.length > 0 ? "active" : undefined}>
        {label}
        {chosen.length > 0 && ` · ${chosen.length}`}
      </summary>
      <div className="pick-menu">
        {options.map((o) => (
          <label key={o.value}>
            <input type="checkbox" checked={chosen.includes(o.value)} onChange={() => toggle(o.value)} />
            {o.label}
          </label>
        ))}
      </div>
    </details>
  );
}

// Search waits until typing pauses, so the board is not reloaded on every key.
function Search({ value, onChange }: { value: string; onChange: (q: string) => void }) {
  const { t } = useEnv();
  const [text, setText] = useState(value);

  useEffect(() => setText(value), [value]);
  useEffect(() => {
    if (text === value) return;
    const timer = setTimeout(() => onChange(text), 300);
    return () => clearTimeout(timer);
  }, [text, value, onChange]);

  return (
    <input
      className="filter-search"
      type="search"
      value={text}
      onChange={(e) => setText(e.target.value)}
      placeholder={t.filters.search}
      aria-label={t.filters.search}
    />
  );
}
