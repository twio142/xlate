# Translation Tool v0.2: Streaming Output

This version adds streaming output. Everything not described here is unchanged from [`../v0.1/SPEC.md`](../v0.1/SPEC.md), and the default (non-streaming) output stays byte-for-byte the same.

## Usage

New flag:

| Flag | Default | Description |
| --- | --- | --- |
| `--stream` | off | Print NDJSON events as results arrive instead of a single JSON object. |

## Output with `--stream`

stdout is a sequence of JSON objects, one per line ([NDJSON](https://github.com/ndjson/ndjson-spec)). Lines are always compact, also when stdout is a terminal. Each object has a `type` field:

```json
{"type":"start","source_lang":"en","target_lang":"zh-Hans","services":["deepl","openai"]}
{"type":"result","service":"deepl","translation":"你好，世界","error":null}
{"type":"delta","service":"openai","text":"你好"}
{"type":"delta","service":"openai","text":"，世界"}
{"type":"result","service":"openai","translation":"你好，世界","error":null}
```

- `start`: exactly one, always the first line. It is printed after language resolution and before any service is queried.
    - `source_lang`, `target_lang`: as in the v0.1 output.
    - `services`: the names of the queried services, in the order the v0.1 `translations` array would use. A consumer knows the stream is complete once it has seen one `result` per name.
- `delta`: zero or more per service, only from services that stream (`openai-compatible`).
    - `service`: the service's name.
    - `text`: the next chunk of the translation, never empty. Leading whitespace of the translation is dropped (the chunks before the first non-whitespace character are not printed, and that chunk is left-trimmed), so the concatenated chunks equal the final `translation` apart from trailing whitespace.
- `result`: exactly one per service, the last event for that service. Its fields are the same as a v0.1 `translations` entry (`service`, `translation`, `error`). `translation` is the canonical text; consumers should replace whatever they built from the deltas with it.
    - If the service fails after some deltas were printed (timeout, connection drop, an error sent mid-stream), the `result` carries the `error` and `translation` is `null`. Consumers discard the partial text.

Ordering: lines for different services interleave freely. `result` events arrive in completion order, not in `services` order, so fast services are shown first. Every line is written with a single `Write` call, so lines are never split.

Exit codes are unchanged. Exit code `2` still prints nothing to stdout, since usage and configuration errors are found before `start`.

History is unchanged: one line is appended after all services finish, with `translations` in `services` order. Deltas are not recorded.

## Execution

- Each service runs under its own timeout as before. The timeout covers the whole request, including the time spent streaming.
- Without `--stream`, every service is called exactly as in v0.1 (`openai-compatible` sends `"stream": false`).

## `openai-compatible` streaming

With `--stream`, the adapter sends `"stream": true` and reads the response as server-sent events:

- A non-2xx status is handled as in v0.1: the body is read as JSON and `error.message` becomes the error.
- If a 2xx response's `Content-Type` is not `text/event-stream`, the server ignored `stream` and the body is parsed as a normal (non-streaming) response. No deltas are printed for it.
- Events are separated by a blank line. `data:` lines (with or without one space after the colon) are joined with `\n` to form the event's data. Lines starting with `:` are comments (e.g. OpenRouter's `: OPENROUTER PROCESSING` keep-alives) and are ignored, as are other fields (`event:`, `id:`, `retry:`).
- Data `[DONE]` ends the stream. Other data is a JSON chunk:
    - A top-level `error` object (sent with status 200 by e.g. OpenRouter when a failure happens mid-stream) fails the service with `error.message`, or `stream error` if that is empty.
    - `choices[0].delta.content`, when non-empty, is the next chunk. Chunks with no choices (e.g. a usage chunk) are skipped.
    - A non-null `choices[0].finish_reason` is noted.
- The body ending without `[DONE]` is an error (`stream ended unexpectedly`) unless a `finish_reason` was seen.
- An empty or whitespace-only translation is an error (`empty content in response`), as in v0.1.
- A single SSE line may be up to 1 MiB.

## Implementation

Adapters that can stream implement an optional interface beside `Service`:

```go
// Streamer is implemented by services that can report partial output.
type Streamer interface {
    // TranslateStream calls emit with each new chunk, in order, from the
    // calling goroutine, and returns the full translation.
    TranslateStream(ctx context.Context, text string, source, target language.Tag, emit func(chunk string)) (string, error)
}
```

The runner gains a streaming variant that uses `TranslateStream` when a service implements it and `Translate` otherwise. It reports deltas and results through callbacks that it serializes with a mutex, and it returns the results in `services` order, as `Run` does. Leading-whitespace trimming of deltas is done in the runner, so adapters emit raw chunks.

Testing: SSE parsing against `httptest.Server` (chunks split across reads, multi-line `data:`, comments, `[DONE]`, missing `[DONE]` with and without `finish_reason`, mid-stream `error`, non-SSE fallback, non-2xx), runner tests for event order and leading-whitespace trimming, and CLI tests for the NDJSON shape.
