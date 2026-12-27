import { useState, type FormEvent, type ReactNode } from "react";
import type { Context, Decision, Recurrence } from "./api";
import type { Placed } from "./Board";
import { localDay } from "./dates";
import { useEnv } from "./env";

interface Props {
  placed: Placed;
  target: "next" | "waiting" | "calendar" | "projects";
  contexts: Context[];
  onCancel: () => void;
  onMove: (decision: Decision) => void;
}

// MoveDialog asks what a list needs to know about the card, as the bot does when clarifying.
export function MoveDialog({ placed, target, contexts, onCancel, onMove }: Props) {
  const { t } = useEnv();
  const form = {
    next: <NextForm contexts={contexts} onMove={onMove} />,
    waiting: <WaitingForm onMove={onMove} />,
    calendar: <CalendarForm onMove={onMove} />,
    projects: <ProjectForm content={placed.card.content} contexts={contexts} onMove={onMove} />,
  }[target];
  return (
    <div className="backdrop" onClick={onCancel}>
      <div className="dialog" onClick={(e) => e.stopPropagation()}>
        <h2 className="title">
          {placed.card.content} → {t.columns[target][0]}
        </h2>
        {form}
        <button className="link" onClick={onCancel}>
          {t.cancel}
        </button>
      </div>
    </div>
  );
}

function ContextChoice({ contexts, onChoose }: { contexts: Context[]; onChoose: (id: string) => void }) {
  return (
    <div className="choices">
      {contexts.map((c) => (
        <button key={c.id} type="button" onClick={() => onChoose(c.id)}>
          {c.name}
        </button>
      ))}
    </div>
  );
}

function NextForm({ contexts, onMove }: { contexts: Context[]; onMove: (d: Decision) => void }) {
  const { t } = useEnv();
  return (
    <>
      <p>{t.chooseContext}</p>
      <ContextChoice contexts={contexts} onChoose={(id) => onMove({ type: "next", context_id: id })} />
    </>
  );
}

function Form({ onSubmit, children }: { onSubmit: () => void; children: ReactNode }) {
  const { t } = useEnv();
  return (
    <form
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        onSubmit();
      }}
    >
      {children}
      <button className="primary" type="submit">
        {t.save}
      </button>
    </form>
  );
}

function WaitingForm({ onMove }: { onMove: (d: Decision) => void }) {
  const { t } = useEnv();
  const [who, setWho] = useState("");
  const [expectedOn, setExpectedOn] = useState("");
  return (
    <Form onSubmit={() => onMove({ type: "waiting", waiting_for: who, expected_on: expectedOn || undefined })}>
      <label>
        {t.whoWaiting}
        <input value={who} onChange={(e) => setWho(e.target.value)} required autoFocus />
      </label>
      <label>
        {t.expectedOn}
        <input type="date" value={expectedOn} onChange={(e) => setExpectedOn(e.target.value)} />
      </label>
    </Form>
  );
}

function CalendarForm({ onMove }: { onMove: (d: Decision) => void }) {
  const { t, tz } = useEnv();
  const [day, setDay] = useState(localDay(new Date(), tz));
  const [time, setTime] = useState("");
  const [repeat, setRepeat] = useState<Recurrence | "">("");
  return (
    <Form onSubmit={() => onMove({ type: "calendar", due_on: day, due_time: time || undefined, recurrence: repeat || undefined })}>
      <label>
        {t.date}
        <input type="date" value={day} onChange={(e) => setDay(e.target.value)} required />
      </label>
      <label>
        {t.time}
        <input type="time" value={time} onChange={(e) => setTime(e.target.value)} />
      </label>
      <label>
        {t.repeat}
        <select value={repeat} onChange={(e) => setRepeat(e.target.value as Recurrence | "")}>
          <option value="">{t.once}</option>
          {Object.entries(t.frequency).map(([rule, label]) => (
            <option key={rule} value={rule}>{label}</option>
          ))}
        </select>
      </label>
    </Form>
  );
}

function ProjectForm({ content, contexts, onMove }: { content: string; contexts: Context[]; onMove: (d: Decision) => void }) {
  const { t } = useEnv();
  const [outcome, setOutcome] = useState("");
  const [plan, setPlan] = useState("");
  const [firstStep, setFirstStep] = useState(content);
  const ready = outcome.trim() !== "" && firstStep.trim() !== "";
  return (
    <>
      <label>
        {t.outcome}
        <input value={outcome} onChange={(e) => setOutcome(e.target.value)} autoFocus />
      </label>
      <label>
        {t.plan}
        <textarea value={plan} onChange={(e) => setPlan(e.target.value)} rows={3} />
      </label>
      <label>
        {t.firstStep}
        <input value={firstStep} onChange={(e) => setFirstStep(e.target.value)} />
      </label>
      <p>{t.firstStepContext}</p>
      <fieldset disabled={!ready}>
        <ContextChoice
          contexts={contexts}
          onChoose={(id) =>
            onMove({ type: "project", outcome, plan, first_step: { content: firstStep, context_id: id } })
          }
        />
      </fieldset>
    </>
  );
}
