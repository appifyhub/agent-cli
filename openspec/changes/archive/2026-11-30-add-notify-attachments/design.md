# Design

## Context

`notify.go` already resolves the destination and opens an authenticated session. `message.go` currently requires text, and `internal/api/client.go` marshals non-nil bodies as JSON. The endpoint client treats any 2xx notification response as success because delivery and charging may already have occurred.

## Goals / Non-Goals

Support local files without duplicating destination or session logic, buffering an entire batch in memory, or teaching the CLI Telegram and WhatsApp media rules. No stdin-as-file convention, glob expansion inside the CLI, album mode, or per-file captions.

## Decisions

1. **One repeatable path flag.** Use a Cobra string-array flag like the existing repeatable `--agent`, not comma-splitting string slices or a variadic positional list. Preserve flag order and duplicates. Expand nothing: the shell owns quoting. Validate each path is a readable regular file (including a symlink resolving to one); check before starting the HTTP upload. Keep handles bounded and close them on all exits. Put only basenames on the wire.
2. **Allow captionless uploads.** Prefer the positional argument over stdin. With no caption, send an empty message string for attachments. Bound piped caption reads and reject oversized input instead of truncating it.
3. **Share the HTTP transport, not the JSON encoder.** Stream repeated `attachments` parts, the required `message`, and optional `platform` on the same escaped route. Keep the existing auth, cancellation, redirect and response handling. Stop and join the producer on early response and local read failure.
4. **Display the delivery error message.** Keep 2xx success handling and low-credit output. Display the sanitized backend delivery error without interpreting it. A lost response means the outcome is unknown. Never automatically resend.

## Risks / Trade-offs

- An old backend may reject multipart → display the classified failure and leave text-only notifications unchanged. Never retry with the caption alone.
- Upload or sequential delivery may outlast the client's bounded HTTP timeout → cancel cleanly and report an unknown outcome if no response arrived; a client timeout cannot prove that sending stopped.
- A file can change or become unreadable after preflight → propagate the streaming failure without claiming a delivery count. A snapshot copy of every file would double local I/O without guaranteeing remote delivery.

## Migration Plan

Ship after the matching `agent-backend` contract is available. Update installed `notify` help and the agent-facing usage guide with the two-screenshot example. No config or credential changes; rolling back the CLI only removes the flag.
