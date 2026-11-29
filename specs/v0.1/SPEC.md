# Translation Tool

A command-line tool that translates text with one or more translation services and prints the results as JSON. Working name: `xlate`.

## Usage

```
xlate [flags] [query]
echo "query" | xlate [flags]
```

- `query`: the text to translate, as a single positional argument. More than one positional argument is a usage error (quote multi-word queries: `xlate "hello world"`). Flags may appear before or after the query (`xlate hello -t ja`). If omitted, the whole of stdin is read and a single trailing newline is stripped. An empty query (after trimming whitespace) is a usage error.

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--source_lang`, `-s` | `auto` | Source language as a language code, or `auto` to detect it. |
| `--target_lang`, `-t` | `auto` | Target language as a language code, or `auto` to choose it from `primary_lang` / `secondary_lang`. |
| `--services` | all enabled services | Comma-separated service names, e.g. `google,deepl`. Names refer to keys in `settings.json`. An unknown or disabled name is a usage error. |
| `--config` | see [Configuration](#configuration) | Path to `settings.json`. |
| `--no-history` | off | Do not write this invocation to history. |
| `-h`, `--help` | | Print usage to stderr and exit `0`. |

Language codes are case-insensitive on input and are normalized to BCP 47 (see [Language codes](#language-codes)). `auto` is matched case-insensitively before tag parsing, since `language.Parse("auto")` fails as not well-formed.

## Output

A single JSON object on stdout:

```json
{
  "source_lang": "en",
  "target_lang": "zh-Hans",
  "translations": [
    { "service": "deepl", "translation": "你好，世界", "error": null },
    { "service": "google", "translation": null, "error": "google: HTTP 400: API key not valid. Please pass a valid API key." }
  ]
}
```

- `source_lang`: the specified source language, or the detected one. `und` if detection was attempted and failed.
- `target_lang`: the specified or chosen target language.
- `translations`: one entry per queried service.
    - `service`: the service's name (its key in `settings.json`).
    - `translation`: the translated text, or `null` on error.
    - `error`: an error message, or `null` on success. Messages are prefixed with the service name.
- Order of `translations`: the order given in `--services`; otherwise alphabetical by service name.

The JSON is pretty-printed (2-space indent) when stdout is a terminal and compact (one line) otherwise.

Diagnostics and warnings go to stderr, never stdout.

### Exit codes

| Code | Meaning |
| --- | --- |
| `0` | At least one service succeeded. |
| `1` | Every queried service failed. The JSON is still printed. |
| `2` | Usage or configuration error (bad flag, unknown service, empty query, invalid `settings.json`, no services enabled). Nothing is printed to stdout. |

## Language resolution

### Detection (`source_lang` is `auto`)

Detection runs locally with [`github.com/pemistahl/lingua-go`](https://github.com/pemistahl/lingua-go) in two passes. The configured languages act as a preference, not a restriction: a language outside them is reported when lingua is clearly confident about it, and the configured languages win whenever it is not.

**Candidate list**, in priority order: `primary_lang`, `secondary_lang`, then `frequent_langs` in the order given. Each is reduced to its base language (e.g. `zh-Hans` → Chinese) and mapped to a lingua `Language`; duplicates by lingua `Language` are dropped, keeping the first occurrence. Config validation has already rejected any language lingua does not support, and requires `primary_lang` and `secondary_lang` to have different base languages, so the list has at least two entries and never contains `lingua.Unknown`.

1. **Pass 1, all languages, low accuracy.** A detector built with `FromAllLanguages().WithLowAccuracyMode()`. Call `ComputeLanguageConfidenceValues(query)` and take the top entry.
    - If its confidence is 0 (input with no letters, such as digits, punctuation or emoji, gives 0 for every language), `source_lang` is `und`. Stop.
    - If it is not in the candidate list and its confidence is at least `outside_threshold` (default `0.5`), `source_lang` is that language's ISO 639-1 code (e.g. `de`). Stop. Confidences sum to 1, so a value of 0.5 or more already beats every other language.
    - Otherwise go to pass 2.
2. **Pass 2, candidate list, high accuracy.** A detector built with `FromLanguages(candidates...)` in the default high-accuracy mode. Call `ComputeLanguageConfidenceValues(query)`; `source_lang` is the top entry's code from the candidate list, keeping the configured script/region subtag (e.g. detecting Chinese with `primary_lang: "zh-Hans"` yields `zh-Hans`).
3. **Chinese/Japanese ambiguity.** lingua assigns Han characters to Chinese unless the text contains kana, so kanji-only text such as `東京大学` is reported as Chinese with confidence 1.0 in either pass. Such text is genuinely ambiguous. If the result is Chinese, the query contains no hiragana or katakana, and Japanese is in the candidate list ahead of Chinese (or Chinese is not in the list at all), `source_lang` is Japanese. Text containing kana is already detected as Japanese by lingua and needs no special handling.

Why two passes, from measurements on lingua-go v1.4.0 (macOS, one process per run):

| Detector | Cost per call (Latin-script text) | Sentence `Hallo Welt, wie geht es dir?` | Word `hello` |
| --- | --- | --- | --- |
| All languages, high accuracy | about 1.9 s, 1.1 GB peak memory | German 0.270 | Sotho 0.173 (English not in top 5) |
| All languages, low accuracy | about 0.2 s, 85 MB peak memory | German 0.960 | Sotho 0.251 |
| Candidates `{zh, en, ja, fr}`, high accuracy | small | English 0.619 (forced into a candidate) | English 0.704 |

All-language high accuracy is too slow and too heavy for a CLI. All-language low accuracy is sharp on sentences but noise on single words, which `outside_threshold` filters out. The candidate pass is accurate on short text but cannot name a language outside the list. Expected outcomes: the German sentence becomes `de`; `hello` falls through to pass 2 and becomes `en`; a single German word such as `danke` (Danish 0.198 in pass 1) falls through and is labelled as some candidate, which is an accepted limitation for single words outside the list.

The detected language is passed to every service explicitly. If `source_lang` is `und`, services are called with their own auto-detect.

### Target selection (`target_lang` is `auto`)

Applies whether `source_lang` was specified or detected.

- If `source_lang` has the same base language as `primary_lang`: `target_lang = secondary_lang`.
- Otherwise (including `und`): `target_lang = primary_lang`.

`und` never matches `primary_lang`. Implementations must test for `language.Und` before comparing base languages, because `language.Und.Base()` returns `en` (with low confidence) in x/text.

Comparison is on the base language subtag only. Scripts and regions of the same language count as the same language: Traditional Chinese text with `primary_lang: "zh-Hans"` is translated to `secondary_lang`, not converted to Simplified Chinese.

If both are specified explicitly, they are used as given, with no special handling when they are equal.

### Language codes

- Internally all languages are BCP 47 tags (`en`, `ja`, `zh-Hans`, `zh-Hant`, `pt-BR`, ...), parsed with `golang.org/x/text/language`.
- Each service adapter maps the internal tag to the service's own code. If a service does not support a language, that service returns an error entry; other services are unaffected.
- Mapping examples:

| Internal | Google | DeepL (source) | DeepL (target) | Youdao |
| --- | --- | --- | --- | --- |
| `en` | `en` | `EN` | `EN-US` | `en` |
| `en-GB` | `en` | `EN` | `EN-GB` | `en` |
| `zh-Hans` | `zh-CN` | `ZH` | `ZH-HANS` | `zh-CHS` |
| `zh-Hant` | `zh-TW` | `ZH` | `ZH-HANT` | `zh-CHT` |
| `pt`, `pt-BR` | `pt-BR` | `PT` | `PT-BR` | `pt` |
| `pt-PT` | `pt-PT` | `PT` | `PT-PT` | `pt` |
| `ja` | `ja` | `JA` | `JA` | `ja` |

- `auto` / `und` maps to each service's auto-detect (omitting the source parameter for Google and DeepL, `auto` for Youdao).

## Configuration

### Location

1. `--config <path>` if given.
2. Otherwise `$XDG_CONFIG_HOME/xlate/settings.json`, with `$XDG_CONFIG_HOME` defaulting to `$HOME/.config`. Per the XDG spec the default also applies when the variable is set but empty or holds a relative path. Do not use `os.UserConfigDir`, which returns `~/Library/Application Support` on macOS.

A missing file is a configuration error (exit `2`) with a message pointing to the expected path.

### Schema

```json
{
  "primary_lang": "zh-Hans",
  "secondary_lang": "en",
  "frequent_langs": ["ja", "fr"],
  "outside_threshold": 0.5,
  "timeout": "10s",
  "history": true,
  "services": {
    "google": { "api_key": "..." },
    "deepl": { "api_key": "..." },
    "youdao": { "app_id": "...", "app_secret": "..." },
    "local-llm": {
      "type": "openai-compatible",
      "base_url": "http://localhost:11434/v1",
      "model": "qwen2.5:14b"
    },
    "openai": {
      "type": "openai-compatible",
      "base_url": "https://api.openai.com/v1",
      "api_key": "...",
      "model": "gpt-4o-mini",
      "enabled": false
    }
  }
}
```

Top-level fields:

| Field | Required | Description |
| --- | --- | --- |
| `primary_lang` | yes | Default target language. |
| `secondary_lang` | yes | Target language when the source is `primary_lang`. Must have a different base language from `primary_lang`. |
| `frequent_langs` | no | Other languages commonly translated from. Added to the detection candidate list, after `primary_lang` and `secondary_lang`, in the order given. |
| `outside_threshold` | no | Minimum pass-1 confidence for a language outside the candidate list to be reported as `source_lang`. Must satisfy `0 < t <= 1`. Default `0.5`. |
| `timeout` | no | Per-service request timeout as a Go duration string. Must be positive. Default `10s`. |
| `history` | no | Whether to write history. Default `true`. `--no-history` overrides it for one call. |
| `services` | yes | Object mapping a service name to its configuration. At least one must be enabled. |

Every configured language must be supported by lingua-go (75 languages); otherwise validation fails. Notable gaps: Norwegian must be written `nb` or `nn` (not `no`), and Cantonese (`yue`) is unsupported. Legacy codes such as `iw` and `in` are canonicalized to `he` and `id` by x/text and are fine. x/text also canonicalizes `tl` to `fil`, so the two cannot be told apart after parsing; both are accepted and mapped to lingua's Tagalog.

Common service fields:

| Field | Description |
| --- | --- |
| `type` | Adapter to use: `google`, `deepl`, `youdao`, or `openai-compatible`. Optional when the service name is itself a built-in type (`google`, `deepl`, `youdao`). |
| `enabled` | Default `true`. Disabled services are skipped by default and rejected in `--services`. |
| `timeout` | Overrides the top-level `timeout` for this service. |

Type-specific fields:

- `google`: `api_key`.
- `deepl`: `api_key`. Keys ending in `:fx` use the free endpoint (`api-free.deepl.com`), others the pro endpoint (`api.deepl.com`).
- `youdao`: `app_id`, `app_secret`.
- `openai-compatible`:
    - `base_url` (required): API base, e.g. `https://api.openai.com/v1`. The adapter calls `{base_url}/chat/completions`.
    - `model` (required).
    - `api_key` (optional, for local servers that need none).
    - `temperature` (optional): default `0`. Set to `null` to omit it from the request, for servers or reasoning models that reject or ignore it.
    - `prompt` (optional): system prompt template. Placeholders `{source_lang}` and `{target_lang}` are replaced with English language names (`auto`/`und` becomes "the detected language"). Default: `You are a translation engine. Translate the user's text from {source_lang} to {target_lang}. Output only the translation, with no explanations, quotes, or notes.`

Multiple `openai-compatible` services may be configured under different names. Adding a new kind of service that is not OpenAI-compatible still means adding an adapter in code.

### Secrets from environment variables

A service's string fields can be set or overridden by an environment variable named `<SERVICE>_<FIELD>`, upper-cased, with every non-alphanumeric character replaced by `_`. Examples: `DEEPL_API_KEY`, `YOUDAO_APP_SECRET`, `LOCAL_LLM_BASE_URL`. The fields checked are those present for the service in `settings.json` plus a fixed list: `api_key`, `app_id`, `app_secret`, `base_url`, `model`, `prompt`. Other fields can only be set in the file, since covering arbitrary fields would mean scanning the whole environment. Environment values take precedence over the file, so secrets can be left out of `settings.json` entirely. Required-field validation runs after the overrides are applied.

Validation scope: required fields are checked only for enabled services, so a disabled service may be left incomplete. An unknown `type` or an invalid `timeout` is reported for every service, enabled or not.

## Execution

- All selected services are queried concurrently, each with its own timeout via `context.Context`.
- A timeout or any HTTP, decoding, or API-level error becomes that service's `error` entry; it never aborts the others.
- No retries.
- No global input length limit. A query that exceeds a service's own limit (e.g. 5000 characters for Youdao, error code `103`) produces an error entry from that service's adapter.
- Translations are trimmed of leading/trailing whitespace before output.

## History

- Stored as JSON Lines at `$XDG_DATA_HOME/xlate/history.jsonl`, with `$XDG_DATA_HOME` defaulting to `$HOME/.local/share` (also when empty or relative). Directories are created as needed, with mode `0700` for the directory and `0600` for the file. These modes apply on creation only (and are reduced by the umask); existing permissions are left alone.
- Each line is written with a single `Write` call on a file opened with `O_APPEND|O_CREATE|O_WRONLY`, so concurrent invocations do not interleave lines.
- One line is appended per invocation that reaches the translation stage (usage and config errors are not recorded), including invocations where every service failed:

```json
{"time":"2026-11-29T10:15:30+08:00","query":"hello, world","source_lang":"en","target_lang":"zh-Hans","translations":[{"service":"deepl","translation":"你好，世界","error":null}]}
```

- Skipped when `history` is `false` in `settings.json` or `--no-history` is given.
- No rotation or size cap.
- A failure to write history prints a warning to stderr and does not change the exit code.
- History is write-only in this version: it is not used as a cache and has no subcommand to read it. `jq` over the file covers inspection.

## Implementation

- Language: Go 1.26 or later (required by current `x/text` and `x/term`), built as a single static binary. `go.mod` declares `go 1.26.0`, since `go mod tidy` rewrites a plain `go 1.26` to that form for these dependencies.
- Dependencies:
    - `github.com/pemistahl/lingua-go` (v1.4.0) for detection.
    - `golang.org/x/text/language` for tags and `golang.org/x/text/language/display` for English language names in the LLM prompt.
    - `golang.org/x/term` for `term.IsTerminal` (TTY detection for pretty-printing). Do not use the `os.ModeCharDevice` check, which treats `/dev/null` as a terminal.
    - `github.com/spf13/pflag` for flags. Required rather than the stdlib `flag` package, which stops parsing at the first positional argument and would treat `-t ja` in `xlate hello -t ja` as query text.
    - HTTP via `net/http`; no vendor SDKs.
- Config durations (`timeout`) need a custom type wrapping `time.Duration` with an `UnmarshalJSON` that calls `time.ParseDuration`, since `time.Duration` only decodes integers (nanoseconds).
- Binary size: lingua-go embeds all of its language models (about 122 MiB / 128 MB across 327 files) via `go:embed`, whatever languages the detector is built from, so the binary will be roughly 125 MB or more. Accepted for now. Runtime cost is set by the detection passes (about 0.2 s and 85 MB per call for Latin-script text, see [Detection](#detection-source_lang-is-auto)), not by the binary size. If the size becomes a problem, vendor lingua-go with unused model folders removed and fix the language set at build time.
- Service interface:

```go
type Service interface {
    Name() string
    // source may be language.Und for auto-detect.
    Translate(ctx context.Context, text string, source, target language.Tag) (string, error)
}
```

- Built-in adapters:
    - `google`: Cloud Translation v2 (`POST https://translation.googleapis.com/language/translate/v2`, `key` query parameter, `format=text`).
    - `deepl`: `POST /v2/translate` with `Authorization: DeepL-Auth-Key <key>`.
    - `youdao`: `POST https://openapi.youdao.com/api` with `signType=v3` and `strict=true` (the default `strict=false` auto-switches between Chinese and English and may ignore `to`). `sign` is the lower-case hex SHA-256 of the UTF-8 bytes of `appKey + input + salt + curtime + appSecret`, where `input` is the query if it is at most 20 characters, otherwise its first 10 characters + its length + its last 10 characters. Characters and length are counted in Unicode code points. A non-zero `errorCode` in the response becomes an error entry.
    - `openai-compatible`: `POST {base_url}/chat/completions` with the system prompt and the query as the user message, `temperature` as configured, no streaming. The result is `choices[0].message.content`; missing choices or null/empty content is an error entry. Decode `error.code` as raw JSON, since it is a string at OpenAI and a number at some compatible servers (e.g. OpenRouter).
- Suggested layout:

```
cmd/xlate/main.go        flag parsing, wiring, output, exit codes
internal/config/         load, env overrides, validation
internal/langs/          detection, target selection, tag helpers
internal/service/        Service interface, registry by type
internal/service/google/ deepl/ youdao/ openai/
internal/history/        JSONL append
```

- Testing: unit tests for target selection, config validation, env overrides, and Youdao signing; adapter tests against `httptest.Server`; detection tests covering both passes: a sentence in a language outside the candidate list (reported as that language), a short word in a candidate language (falls through to pass 2), kanji-only text with Chinese and Japanese in both priority orders and with Chinese absent from the list, and input with no letters. See `RESEARCH.md` for API details and sources.

## Out of scope for this version

- Reading history, caching, deduplicating queries, or rotating the history file.
- Dictionary data for single words (phonetics, parts of speech, alternative meanings), e.g. from Youdao's `basic` field. A later version may add an optional `details` field to each translation entry.
- Non-JSON output formats.
- Streaming output (planned for v2, deferred because there is no OpenAI-compatible API to test token streaming against yet). Sketch: a `--stream` flag switches stdout to NDJSON events: `start` (source and target language), `delta` (partial text from `openai-compatible` services via SSE), and `result` (one per service, same fields as a `translations` entry). Services that cannot stream emit only `result`. The default single-object output stays unchanged.
- Translating files or HTML.
