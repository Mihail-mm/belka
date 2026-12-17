import { useState, type FormEvent, type KeyboardEvent } from "react";
import type { Property } from "./api";
import { useEnv } from "./env";
import { normalizeTag } from "./tags";

interface TagsProps {
  tags: string[];
  options: string[]; // the user's tags, for autocomplete
  onChange: (tags: string[]) => void;
}

// TagsEditor shows a card's tags as chips; Enter, space or comma adds the typed one.
export function TagsEditor({ tags, options, onChange }: TagsProps) {
  const { t } = useEnv();
  const [draft, setDraft] = useState("");
  const tag = normalizeTag(draft);

  const add = () => {
    if (!draft.trim() || tag === null) return;
    if (!tags.includes(tag)) onChange([...tags, tag]);
    setDraft("");
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === " " || e.key === ",") {
      e.preventDefault();
      add();
    }
  };

  return (
    <div className="tags-editor">
      {tags.map((name) => (
        <span className="tag" key={name}>
          #{name}
          <button className="link" aria-label={`${t.delete} #${name}`} onClick={() => onChange(tags.filter((x) => x !== name))}>
            ×
          </button>
        </span>
      ))}
      <input
        className={draft.trim() && tag === null ? "invalid" : undefined}
        list="tag-options"
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={onKeyDown}
        onBlur={add}
        placeholder={t.addTag}
        aria-label={t.addTag}
      />
      <datalist id="tag-options">
        {options
          .filter((o) => !tags.includes(o))
          .map((o) => (
            <option key={o} value={o} />
          ))}
      </datalist>
    </div>
  );
}

interface PropertiesProps {
  properties: Property[];
  options: Record<string, string[]>; // every key the user has used, with its values
  onChange: (properties: Property[]) => void;
}

// CustomProperties lists the user's own "key: value" rows of a card, editable in place.
export function CustomProperties({ properties, options, onChange }: PropertiesProps) {
  const { t } = useEnv();
  const [adding, setAdding] = useState<Property | null>(null);

  const setValue = (key: string, value: string) =>
    onChange(properties.map((p) => (p.key === key ? { key, value: value.trim() } : p)));
  const remove = (key: string) => onChange(properties.filter((p) => p.key !== key));

  const add = (e: FormEvent) => {
    e.preventDefault();
    if (!adding) return;
    const key = adding.key.trim();
    if (!key || properties.some((p) => p.key === key)) return;
    onChange([...properties, { key, value: adding.value.trim() }]);
    setAdding(null);
  };

  return (
    <>
      {properties.length > 0 && (
        <dl className="props">
          {properties.map((p, n) => (
            <div className="prop" key={p.key}>
              <dt>
                <span className="prop-icon">▸</span>
                {p.key}
              </dt>
              <dd className="prop-edit">
                <input
                  defaultValue={p.value}
                  aria-label={p.key}
                  list={`property-values-${n}`}
                  onBlur={(e) => e.target.value.trim() !== p.value && setValue(p.key, e.target.value)}
                  onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
                />
                <ValueOptions id={`property-values-${n}`} values={options[p.key] ?? []} />
                <button className="link" aria-label={`${t.delete} ${p.key}`} onClick={() => remove(p.key)}>
                  ×
                </button>
              </dd>
            </div>
          ))}
        </dl>
      )}
      {adding ? (
        <form className="add-property" onSubmit={add}>
          <input
            autoFocus
            list="property-keys"
            value={adding.key}
            onChange={(e) => setAdding({ ...adding, key: e.target.value })}
            placeholder={t.propertyKey}
            aria-label={t.propertyKey}
          />
          <datalist id="property-keys">
            {Object.keys(options).map((k) => (
              <option key={k} value={k} />
            ))}
          </datalist>
          <input
            list="new-property-values"
            value={adding.value}
            onChange={(e) => setAdding({ ...adding, value: e.target.value })}
            placeholder={t.propertyValue}
            aria-label={t.propertyValue}
          />
          <ValueOptions id="new-property-values" values={options[adding.key.trim()] ?? []} />
          <button className="primary" disabled={!adding.key.trim()}>
            {t.save}
          </button>
          <button type="button" onClick={() => setAdding(null)}>
            {t.cancel}
          </button>
        </form>
      ) : (
        <button className="link add-property-button" onClick={() => setAdding({ key: "", value: "" })}>
          + {t.addProperty}
        </button>
      )}
    </>
  );
}

function ValueOptions({ id, values }: { id: string; values: string[] }) {
  return (
    <datalist id={id}>
      {values.map((v) => (
        <option key={v} value={v} />
      ))}
    </datalist>
  );
}
