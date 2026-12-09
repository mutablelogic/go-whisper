# Tasks

## Task Operations

Transcriptions, translations and speech run as tasks. A task's record has its `id`, its `kind`, such as `transcribe`, its `request`, its `state` and `progress`, when it was `queued_at`, `started_at` and `finished_at`, and its `error`, an error response, when it failed. It doesn't keep the task's output. A task is `queued`, then `running`, then `done`, `error` or `cancelled`. Finished tasks' records are deleted after a while, set by the server.

### GET /task

List tasks, in the order they were queued, a page at a time. A page has at most `limit` tasks, starting at `offset`, and `count` is the number which match. Filter by `state` and `kind`. Returns 400 if the query is invalid.

### GET /task/{id}

Get a task. Returns 400 if the id isn't a UUID, or 404 if there's no task.

### DELETE /task/{id}

Delete a task's record, when it's finished, and return it. It doesn't cancel the task. Returns 400 if the id isn't a UUID, 404 if there's no task, or 409 if it's running: cancel it first.

### POST /task/{id}/cancel

Cancel a task which is queued or running, and return it once it's cancelled. The request which started it then ends, with a 409. Returns 400 if the id isn't a UUID, 404 if there's no task, or 409 if it has finished.
