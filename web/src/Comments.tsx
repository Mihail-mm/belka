import { useState, type FormEvent, type KeyboardEvent } from "react";
import { api, type Comment } from "./api";
import { formatDay, formatTime } from "./dates";
import { useEnv } from "./env";
import { Linked } from "./Linked";

interface Props {
  itemId: string;
  initial: Comment[];
  onError: (err: unknown) => void;
}

// Comments is an item's comment thread, oldest first, with a box to write the next one.
export function Comments({ itemId, initial, onError }: Props) {
  const { t } = useEnv();
  const [comments, setComments] = useState(initial);
  const [draft, setDraft] = useState("");

  const add = (e: FormEvent) => {
    e.preventDefault();
    if (!draft.trim()) return;
    api.addComment(itemId, draft).then((c) => {
      setComments((cs) => [...cs, c]);
      setDraft("");
    }, onError);
  };

  const replace = (c: Comment) => setComments((cs) => cs.map((x) => (x.id === c.id ? c : x)));
  const remove = (id: string) => setComments((cs) => cs.filter((x) => x.id !== id));

  return (
    <section className="comments">
      <h3>
        {t.comments} {comments.length > 0 && <span className="muted">{comments.length}</span>}
      </h3>
      {comments.length === 0 && <p className="muted">{t.noComments}</p>}
      {comments.map((c) => (
        <CommentView key={c.id} comment={c} onEdited={replace} onDeleted={remove} onError={onError} />
      ))}
      <form className="composer" onSubmit={add}>
        <textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={submitOnCtrlEnter}
          placeholder={t.commentPlaceholder}
          aria-label={t.comments}
          rows={3}
        />
        <button className="primary" disabled={!draft.trim()}>
          {t.send}
        </button>
      </form>
    </section>
  );
}

interface CommentProps {
  comment: Comment;
  onEdited: (c: Comment) => void;
  onDeleted: (id: string) => void;
  onError: (err: unknown) => void;
}

function CommentView({ comment, onEdited, onDeleted, onError }: CommentProps) {
  const { t, locale, tz } = useEnv();
  const [editing, setEditing] = useState<string | null>(null);
  const [confirming, setConfirming] = useState(false);
  const created = new Date(comment.created_at);

  const save = (e: FormEvent) => {
    e.preventDefault();
    if (editing === null || !editing.trim()) return;
    api.editComment(comment.id, editing).then((c) => {
      onEdited(c);
      setEditing(null);
    }, onError);
  };

  const remove = () => api.deleteComment(comment.id).then(() => onDeleted(comment.id), onError);

  return (
    <article className="comment">
      <header>
        <time dateTime={comment.created_at}>
          {formatDay(created, locale, tz, new Date())}, {formatTime(created, locale, tz)}
        </time>
        {comment.edited_at && <span className="muted">· {t.edited}</span>}
        {editing === null && !confirming && (
          <span className="comment-actions">
            <button className="link" onClick={() => setEditing(comment.body)}>
              {t.edit}
            </button>
            <button className="link" onClick={() => setConfirming(true)}>
              {t.delete}
            </button>
          </span>
        )}
        {confirming && (
          <span className="comment-actions">
            {t.deleteComment}
            <button className="link danger" onClick={remove}>
              {t.yes}
            </button>
            <button className="link" onClick={() => setConfirming(false)}>
              {t.cancel}
            </button>
          </span>
        )}
      </header>
      {editing === null ? (
        <p className="comment-body">
          <Linked text={comment.body} />
        </p>
      ) : (
        <form className="composer" onSubmit={save}>
          <textarea
            value={editing}
            onChange={(e) => setEditing(e.target.value)}
            onKeyDown={submitOnCtrlEnter}
            aria-label={t.edit}
            rows={3}
            autoFocus
          />
          <div className="composer-buttons">
            <button type="button" onClick={() => setEditing(null)}>
              {t.cancel}
            </button>
            <button className="primary" disabled={!editing.trim()}>
              {t.save}
            </button>
          </div>
        </form>
      )}
    </article>
  );
}

function submitOnCtrlEnter(e: KeyboardEvent<HTMLTextAreaElement>) {
  if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    e.currentTarget.form?.requestSubmit();
  }
}
