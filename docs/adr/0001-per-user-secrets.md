# ADR 0001: Per-user secrets are encrypted in the application

Status: accepted, December 2026.

## Context

Google Calendar sync keeps a refresh token per user. A refresh token gives lasting
access to the user's calendars, so a leaked database dump or backup must not expose
it. Backups go off the VPS (restic), and the database is also reachable by anyone
with Docker access on the host. Later features (Telegram userbot sessions) will store
similar secrets.

## Decision

- Secrets are encrypted by the application before they reach Postgres, with
  AES-256-GCM (`internal/google/cipher.go`). The column holds `nonce || ciphertext`;
  GCM also detects tampering.
- The key is 32 random bytes, base64, in the environment (`BELKA_TOKEN_KEY` in the
  root-only `/etc/belka/runtime.env`). Production and staging have different keys.
  The key is never in the database, in backups or in the repository.
- Tokens are decrypted only for a Google call and never logged.
- Disconnecting revokes the token at Google and deletes the row.

## Consequences

- A database dump or backup alone does not reveal tokens; an attacker needs the key
  from the host as well.
- Losing the key, or changing it, makes the stored tokens unreadable, and Belka can
  no longer revoke them. Disconnect then only deletes the row and tells the user to
  remove Belka's access in their Google Account; after that they can connect again.
  There is no key rotation yet; when it is needed, a key ID can be prepended to the
  sealed value.
- Not chosen: `pgcrypto` (the key would travel in SQL and could appear in logs) and
  an external KMS (too heavy for a single VPS).
