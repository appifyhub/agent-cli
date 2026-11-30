# Spec Delta

## Purpose

Let users send local files through the CLI's existing notification command without choosing a platform-specific media type or a separate destination.

## ADDED Requirements

### Requirement: Repeatable ordered attachments
`notify` SHALL accept one local path per `--attach` occurrence and preserve occurrence order, including literal spaces and commas in paths. It SHALL retain existing destination and credential selection and send one multipart request with repeated `attachments` parts, not a request per path. Without attachments it SHALL retain the existing JSON request and text input rules.

#### Scenario: Compare two screenshots
- **WHEN** the user runs `abot notify "Before and after" --attach before.png --attach "after, revised.png"`
- **THEN** the chosen notification destination receives one request with the two named files in that order and `Before and after` as `message`

### Requirement: Caption belongs to the attachments
With attachments, the CLI SHALL send the positional argument or piped text as the caption. It SHALL send the `message` form field as an empty string when no caption is supplied and SHALL NOT send a separate text notification. Text-only sends still require a nonblank message.

#### Scenario: No caption in a terminal
- **WHEN** the user runs `abot notify --attach report.pdf` with terminal stdin
- **THEN** the command uploads the file with an empty `message` field without prompting

#### Scenario: Piped caption
- **WHEN** the user pipes `Nightly report` to `abot notify --attach report.pdf` without a positional argument
- **THEN** that text is sent as the caption; stdin is not treated as another attachment

### Requirement: Check all paths before upload
The CLI SHALL reject missing, unreadable or non-regular files before starting an upload and identify the offending path. It SHALL NOT embed file contents or absolute directory paths in multipart filenames.

#### Scenario: Later path is missing
- **WHEN** the first path is readable but the second does not exist
- **THEN** the command exits unsuccessfully, names the second path locally and sends no upload request

### Requirement: Report delivery without replay
The CLI SHALL treat any successful notification status as success even without receipt metadata. It SHALL display the delivery error message without parsing it and SHALL NOT infer progress from a lost response or replay a batch.

#### Scenario: Backend stops on the second item
- **WHEN** the backend reports that one of three attachments was confirmed
- **THEN** the CLI exits unsuccessfully and displays the message without listing individual files

#### Scenario: No response after submission
- **WHEN** the connection drops before the CLI receives a status for the upload
- **THEN** it reports an unknown delivery outcome without claiming that no files were sent and without resubmitting them
