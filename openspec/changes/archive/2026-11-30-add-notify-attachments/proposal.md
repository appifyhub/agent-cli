# Proposal

## Why

`abot notify` can tell a chat that a comparison or report is ready, but cannot send the screenshots or report itself. Users should be able to attach local files to the same command without choosing a new destination or learning platform-specific media options.

## What Changes

- Add repeatable `--attach <path>` to `abot notify`, one local file per occurrence. Preserve flag order and existing `--chat`, `--platform`, and default destination selection.
- With attachments, use the positional message or piped text to caption the first item. Send an empty string when no caption is supplied. Text-only behavior is unchanged.
- For example, `abot notify "Before and after" --attach ./before.png --attach ./after.png` uploads two files in that order, with “Before and after” as the message. The backend applies the destination's media mode and attributes the first attachment.
- Check all files before streaming one multipart request with ordered `attachments`, the required `message`, and `platform` where applicable. Media classification stays on the backend.
- If delivery stops partway through, display the backend's delivery error message. Do not automatically resend.

## Capabilities

### New Capabilities

- `notify-attachments`: Attach ordered local files to a CLI notification and use its message as the first attachment's caption.

### Modified Capabilities

## Impact

Affects `notify` argument and stdin handling, the notification HTTP client, command help, and CLI tests. Attachment sends depend on the companion `add-notify-attachments` change in `agent-backend`; text-only sends remain compatible with existing backends.
