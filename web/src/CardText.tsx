import { useState, type FormEvent } from "react";
import { api, type Item } from "./api";
import { useEnv } from "./env";
import { Linked } from "./Linked";
import { canShorten, joinParagraphs, splitTitle } from "./text";

interface Props {
  item: Item;
  readOnly: boolean;
  onSaved: (content: string, description: string) => void;
  onError: (err: unknown) => void;
}

// CardText is the card's title with its description below, edited together.
export function CardText({ item, readOnly, onSaved, onError }: Props) {
  const { t } = useEnv();
  const [draft, setDraft] = useState<{ title: string; description: string } | null>(null);

  const startEditing = () => setDraft({ title: item.content, description: item.description });

  const shorten = () =>
    setDraft((d) => {
      if (!d) return d;
      const { title, rest } = splitTitle(d.title);
      return { title, description: joinParagraphs(rest, d.description) };
    });

  const save = (e: FormEvent) => {
    e.preventDefault();
    if (!draft || !draft.title.trim()) return;
    const title = draft.title.trim();
    const description = draft.description.trim();
    api.setText(item.id, title, description).then(() => {
      onSaved(title, description);
      setDraft(null);
    }, onError);
  };

  if (draft === null) {
    return (
      <>
        <h2 className={readOnly ? "title" : "title editable"} onClick={readOnly ? undefined : startEditing}>
          {item.content ? <Linked text={item.content} /> : "…"}
        </h2>
        {item.description && <p className="card-description">
            <Linked text={item.description} />
          </p>}
        {!readOnly && (
          <div className="text-actions">
            <button className="link" onClick={startEditing}>
              {item.description ? t.edit : t.addDescription}
            </button>
            {canShorten(item.content) && (
              <button
                className="link"
                onClick={() => {
                  startEditing();
                  shorten();
                }}
              >
                ✂ {t.shorten}
              </button>
            )}
          </div>
        )}
      </>
    );
  }

  return (
    <form className="text-editor" onSubmit={save}>
      <textarea
        className="title-input"
        value={draft.title}
        onChange={(e) => setDraft({ ...draft, title: e.target.value })}
        aria-label={t.cardTitle}
        rows={2}
        autoFocus
      />
      <textarea
        value={draft.description}
        onChange={(e) => setDraft({ ...draft, description: e.target.value })}
        aria-label={t.props.description}
        placeholder={t.descriptionPlaceholder}
        rows={5}
      />
      <div className="composer-buttons">
        {canShorten(draft.title) && (
          <button type="button" onClick={shorten}>
            ✂ {t.shorten}
          </button>
        )}
        <button type="button" onClick={() => setDraft(null)}>
          {t.cancel}
        </button>
        <button className="primary" disabled={!draft.title.trim()}>
          {t.save}
        </button>
      </div>
    </form>
  );
}
