# Tasks

## 1. Add the upload contract to the API client

- [x] 1.1 Verify streamed multipart notification requests preserve escaped routes, auth, attachment order, filenames and bytes, the required message, and private-route platform selection.
- [x] 1.2 Handle cancellation, input read failure and early server rejection without leaving the upload producer or files open. Test those paths offline and assert no automatic second request; retain existing JSON notification endpoint tests.
- [x] 1.3 Keep the existing error envelope and verify success with an unreadable receipt and failure on a lost response.

## 2. Extend the notify command

- [x] 2.1 Add repeatable `--attach` and local readable-file preflight. Cover spaces, commas, repeated paths, directories and a missing later path in command tests; verify an invalid batch makes no upload request.
- [x] 2.2 Verify captionless uploads send an empty message part, positional captions take precedence, and piped reads stay bounded. Keep text-only behavior unchanged.
- [x] 2.3 Verify the CLI displays a partial-delivery message, reports lost responses as unknown, and never replays.
- [x] 2.4 Verify help and agent-facing usage show the comparison example, optional caption and repeatable flag.

## 3. Verify the companion contract offline

- [x] 3.1 Run the command against a local backend fixture for a two-screenshot comparison and a document followed by a photo. Verify one upload with the agreed fields, existing destination selection, normal success/low-credit output and no standalone text request.
