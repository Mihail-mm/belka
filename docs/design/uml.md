# UML diagrams (DRAFT v0.1)

> Diagrams are Mermaid and render on GitHub. Scope: MVP. Data structures are in [data-model.md](data-model.md), endpoints in [api.md](api.md).

## 1. Components (modular monolith)

Dependencies point inwards: adapters → application → domain. Modules talk to each other only through their application services.

```mermaid
flowchart LR
    subgraph clients[Clients]
        TG[Telegram app]
        WEB[React web — later]
    end

    subgraph belka[belka binary]
        subgraph in[Inbound adapters]
            BOT[telegram bot<br/>long polling]
            HTTP[HTTP API<br/>/api/v1 — later<br/>/healthz /readyz — MVP]
        end
        subgraph app[Application services]
            IDN[identity]
            SET[settings]
            CAP[capture]
            GTD[gtd<br/>items · projects · contexts]
            CLR[clarify]
            SCH[scheduler]
            REV[review]
        end
        subgraph out[Outbound adapters]
            PG[(postgres repo)]
            STT[transcriber]
            NOT[notifier<br/>Telegram sender]
        end
        I18N[i18n]
    end

    TG --> BOT
    WEB --> HTTP
    BOT --> IDN & CAP & CLR & GTD & SET & REV
    HTTP --> IDN & CAP & CLR & GTD & SET & REV
    CAP --> GTD
    CAP --> STT
    CLR --> GTD
    GTD --> SCH
    SET --> SCH
    SCH --> NOT
    IDN & SET & GTD & SCH & REV --> PG
    BOT & NOT --> I18N
    STT --> EXT1[STT API]
    NOT --> EXT2[Telegram Bot API]
    PG --> DB[(PostgreSQL)]
```

Ports (Go interfaces owned by the application layer): `Repository` per aggregate, `Transcriber`, `Notifier`, `Clock` (for tests).

## 2. Domain classes

```mermaid
classDiagram
    class User {
        +UUID id
        +Locale locale
        +Location timezone
        +Time? botBlockedAt
    }
    class Settings {
        +LocalTime dailyReviewTime
        +Weekday weeklyReviewDay
        +LocalTime weeklyReviewTime
        +NextDaily(now) Time
        +NextWeekly(now) Time
    }
    class Item {
        +UUID id
        +List list
        +string content
        +Source source
        +Transcription transcription
        +UUID? projectID
        +UUID? contextID
        +Due? due
        +Waiting? waiting
        +Time? completedAt
        +Clarify(Decision) error
        +Complete(now) error
        +Reopen() error
    }
    class Decision {
        <<union>>
        Trash
        Note
        Waiting: who, expectedAt
        Calendar: dueAt, allDay
        Someday
        Next: contextID
        DoneNow
        Project: title, outcome, plan, firstStep
    }
    class Project {
        +UUID id
        +string title
        +string outcome
        +string plan
        +ProjectStatus status
        +Complete(now) error
    }
    class Context {
        +UUID id
        +string name
        +int position
    }
    class Reminder {
        +UUID id
        +ReminderKind kind
        +UUID? itemID
        +Time fireAt
        +Time? sentAt
    }
    class List {
        <<enumeration>>
        inbox
        trash
        notes
        waiting
        calendar
        someday
        next
    }

    User "1" --> "1" Settings
    User "1" --> "*" Item
    User "1" --> "*" Project
    User "1" --> "*" Context
    Project "0..1" o-- "*" Item : steps
    Context "0..1" <-- "*" Item : next actions
    Item "1" --> "*" Reminder
    Item ..> Decision : Clarify
    Item --> List
```

Invariants live in `Item.Clarify` and mirror the DB `CHECK`s: `next` needs a context, `calendar` needs a due date, `waiting` needs "who".

## 3. Clarify flow (activity)

One inbox item at a time, oldest first. This is the methodology flow from PLAN.md §2 turned into bot steps; every leaf is one `Decision`.

```mermaid
flowchart TD
    S([Oldest inbox item]) --> A{Actionable?}
    A -- no --> A1{Useful later?}
    A1 -- no --> TRASH[Trash]
    A1 -- yes --> NOTE[Notes]
    A -- yes --> M{Mine?}
    M -- no --> WAIT[Waiting<br/>ask: who? expected by?]
    M -- yes --> N{Now?}
    N -- no --> N1{Fixed date/time?}
    N1 -- yes --> CAL[Calendar<br/>ask: date/time]
    N1 -- no --> SOME[Someday/Maybe]
    N -- yes --> ST{Single step?}
    ST -- no --> PRJ[Project<br/>ask: title, done criterion, plan, first step]
    PRJ --> ST
    ST -- yes --> T{Under 2 minutes?}
    T -- yes --> DO{Do it now?}
    DO -- done --> DONE[Completed]
    DO -- later --> NEXT
    T -- no --> NEXT[Next actions<br/>ask: context]
    TRASH & NOTE & WAIT & CAL & SOME & DONE & NEXT --> R{Inbox empty?}
    R -- no --> S
    R -- yes --> E([Inbox zero 🎉])
```

## 4. Item lifecycle (state)

```mermaid
stateDiagram-v2
    [*] --> inbox : capture (text / voice)
    inbox --> trash
    inbox --> notes
    inbox --> waiting
    inbox --> calendar
    inbox --> someday
    inbox --> next
    inbox --> completed : 2-minute rule
    someday --> inbox : weekly review
    someday --> trash : weekly review
    waiting --> next : answer received, follow-up needed
    waiting --> completed
    calendar --> completed
    next --> completed
    completed --> next : reopen
    trash --> inbox : undo
    trash --> [*] : purge (post-MVP)
    notes --> [*] : delete
```

`completed` is `completed_at IS NOT NULL`; the item keeps its `list`.

## 5. Sequences

### 5.1 Voice capture — instant reply, transcription in background

```mermaid
sequenceDiagram
    actor U as User
    participant TG as Telegram
    participant BOT as bot adapter
    participant CAP as capture
    participant DB as Postgres
    participant STT as Transcriber

    U->>TG: voice message
    TG-->>BOT: getUpdates → message.voice(file_id)
    BOT->>CAP: CaptureVoice(userID, fileID)
    CAP->>DB: INSERT item (inbox, voice, transcription=pending)
    CAP-->>BOT: item
    BOT-->>U: "✓ In inbox" (instant)
    CAP-)STT: go transcribe(item)
    STT->>TG: getFile + download OGG
    STT->>STT: speech-to-text
    STT-->>CAP: text | error
    alt success
        CAP->>DB: UPDATE item SET content, transcription=done
        CAP-)BOT: Transcribed(item)
        BOT-->>U: edit reply: "✓ In inbox: «…text…»"
    else failure
        CAP->>DB: UPDATE item SET transcription=failed
        CAP-)BOT: TranscriptionFailed(item)
        BOT-->>U: "Saved as audio, could not transcribe"
    end
```

### 5.2 Clarify one item via inline buttons

```mermaid
sequenceDiagram
    actor U as User
    participant BOT as bot adapter
    participant DS as tg_dialog_states
    participant CLR as clarify
    participant GTD as gtd
    participant SCH as scheduler

    U->>BOT: /inbox
    BOT->>GTD: OldestInbox(userID)
    GTD-->>BOT: item
    BOT->>DS: save {itemID, step: actionable}
    BOT-->>U: item text + [Yes] [No]
    loop until a leaf of the flow
        U->>BOT: callback_data "c:<step>:<answer>"
        BOT->>DS: load + advance step
        BOT-->>U: next question / input prompt
    end
    BOT->>CLR: Apply(userID, itemID, Decision)
    CLR->>GTD: item.Clarify(decision) + save (one tx)
    GTD->>SCH: Reschedule(item) if calendar / waiting
    BOT->>DS: clear
    BOT-->>U: "✓ Moved to <list>" + next inbox item
```

### 5.3 Scheduler — DB is touched only on changes

```mermaid
sequenceDiagram
    participant SCH as scheduler
    participant DB as Postgres
    participant NOT as notifier

    Note over SCH: startup
    SCH->>DB: SELECT min(fire_at) WHERE sent_at IS NULL
    SCH->>SCH: timer := nearest fire_at
    Note over SCH: idle, DB may scale to zero
    alt reminder created/changed (in-process call)
        SCH->>SCH: reset timer if earlier
    else timer fires
        SCH->>DB: SELECT due reminders (fire_at <= now, sent_at IS NULL)
        loop each reminder
            SCH->>NOT: send (localized)
            alt sent
                SCH->>DB: tx: SET sent_at; INSERT next occurrence if ritual
            else bot blocked
                SCH->>DB: SET users.bot_blocked_at, sent_at
            else transient error
                SCH->>DB: SET fire_at = now + 1 min
            end
        end
        SCH->>DB: SELECT min(fire_at) WHERE sent_at IS NULL
        SCH->>SCH: timer := nearest fire_at
    end
```

## 6. Deployment

```mermaid
flowchart LR
    subgraph vps[Webdock VPS · Docker Compose]
        subgraph prod[project belka]
            APP[belka<br/>one container]
            PGC[(postgres<br/>pgvector pg17)]
        end
        subgraph stg[project belka-staging]
            SAPP[belka<br/>one container]
            SPG[(postgres)]
        end
        DEPLOY[belka-deploy<br/>root-owned script]
        BACKUP[belka-backup<br/>systemd timer]
    end
    APP --> PGC
    SAPP --> SPG
    APP & SAPP -->|long polling| TGAPI[Telegram Bot API]
    APP & SAPP -->|HTTPS| STTAPI[OpenAI transcription]
    BACKUP -- pg_dump --> PGC
    BACKUP -- restic, encrypted --> R2[(Cloudflare R2)]
    GH[GitHub Actions] -- image :sha --> GHCR[GHCR]
    GH -- SSH, on merge to main --> DEPLOY
    DEPLOY -- predeploy backup --> BACKUP
    DEPLOY -- pull, start, check /readyz --> APP
    GHCR --> APP & SAPP
```

One `belka` container per environment is a hard constraint: Telegram rejects two concurrent `getUpdates` consumers (`409 Conflict`), and the in-memory scheduler timer must exist exactly once. A deploy replaces the container rather than starting a second one; staging uses its own bot token, so it never competes with production.
