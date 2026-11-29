# xlate implementation plan

This plan implements `SPEC.md` one module at a time, bottom-up, so each step builds only on steps that are already tested. API details and sources for every external service are in `RESEARCH.md`.

## Conventions

- Each step ends with `go vet ./...` and `go test ./...` passing. Do not start the next step until they do. Run `go test -race ./...` at the end of steps 5, 10 and 11, which involve concurrency.
- Tests are table-driven and live next to the code (`foo_test.go`). They use only the standard `testing` package and `net/http/httptest`; no assertion libraries.
- Tests never touch the network, the real `$HOME`, or real credentials. Use `t.TempDir()` for files, `t.Setenv` or an injected `getenv` function for environment variables, and synthetic placeholders such as `test-key` or `app-id-123` for credentials.
- Code that depends on the outside world takes it as a parameter so tests can replace it: base URLs and `*http.Client` for adapters, a `getenv func(string) string` for config and paths, a clock and a salt generator for Youdao, `io.Reader`/`io.Writer` and an `isTTY bool` for the CLI.
- Tests that load real lingua models are slow (seconds per test binary, about 85 MB to 1 GB of memory). They call `if testing.Short() { t.Skip(...) }`, so `go test -short ./...` stays fast during development.

## Step 0: module scaffold

Files: `go.mod`, `cmd/xlate/main.go` (stub), empty package directories.

- `go mod init xlate`; `go.mod` ends up declaring `go 1.26.0` (what `go mod tidy` writes for these dependencies).
- `go get github.com/pemistahl/lingua-go@v1.4.0 golang.org/x/text golang.org/x/term github.com/spf13/pflag`.
- Layout, as in the spec:

```
cmd/xlate/               main.go, run.go
internal/langs/          tags.go, target.go, detect.go
internal/config/         config.go, duration.go, paths.go
internal/service/        service.go, registry.go, runner.go, httputil.go
internal/service/google/ deepl/ youdao/ openai/
internal/history/        history.go
```

- `main.go` only prints a placeholder and exits 0 for now.

Tests: none. Done when `go build ./...` succeeds.

## Step 1: `internal/langs`, tags and lingua mapping

File: `tags.go`.

Implement:

- `ParseLang(s string) (tag language.Tag, auto bool, err error)`: trims, matches `auto` case-insensitively before parsing (because `language.Parse("auto")` fails), otherwise `language.Parse` (which is case-insensitive and canonicalizes `iw` to `he`, `in` to `id`).
- `SameBase(a, b language.Tag) bool`: false if either is `language.Und`, otherwise compares `Base()`. The `Und` check is required because `language.Und.Base()` returns `en`.
- `ToLingua(t language.Tag) lingua.Language`: maps the tag's base ISO 639-1 code to lingua via `lingua.GetIsoCode639_1FromValue` or the equivalent lookup in `RESEARCH.md`; returns `lingua.Unknown` when unsupported.
- `FromLingua(l lingua.Language) language.Tag`: the language's ISO 639-1 code parsed as a tag (e.g. German → `de`).
- `EnglishName(t language.Tag) string`: `display.English.Tags().Name(t)`; for `Und` returns `the detected language` (used by the LLM prompt).

Tests (`tags_test.go`):

| Function | Input | Expected |
| --- | --- | --- |
| `ParseLang` | `auto`, `AUTO`, ` Auto ` | `auto = true` |
| `ParseLang` | `EN-us` | `en-US` |
| `ParseLang` | `iw` | `he` |
| `ParseLang` | `zh-hans` | `zh-Hans` |
| `ParseLang` | `not a tag!` | error |
| `SameBase` | `zh-Hans`, `zh-Hant` | true |
| `SameBase` | `zh-Hans`, `zh-TW` | true |
| `SameBase` | `en`, `en-GB` | true |
| `SameBase` | `en`, `fr` | false |
| `SameBase` | `Und`, `en` | false (the `Und.Base() == en` trap) |
| `ToLingua` | `en`, `zh-Hans`, `ja`, `nb`, `tl` | English, Chinese, Japanese, Bokmal, Tagalog |
| `ToLingua` | `fil` (x/text's canonical form of `tl`) | Tagalog |
| `ToLingua` | `no`, `yue` | `lingua.Unknown` |
| `FromLingua` | German, Japanese | `de`, `ja` |
| `EnglishName` | `pt-BR`, `zh-Hant`, `ja`, `Und` | `Brazilian Portuguese`, `Traditional Chinese`, `Japanese`, `the detected language` |

## Step 2: `internal/langs`, target selection

File: `target.go`.

Implement `SelectTarget(source, primary, secondary language.Tag) language.Tag`: returns `secondary` if `SameBase(source, primary)`, otherwise `primary`. Only called when `--target_lang` is `auto`.

Tests (`target_test.go`), with `primary = zh-Hans`, `secondary = en` unless noted:

| Source | Expected target |
| --- | --- |
| `zh-Hans` | `en` |
| `zh-Hant` | `en` (same base language, not converted to Simplified) |
| `en` | `zh-Hans` |
| `de` | `zh-Hans` |
| `Und` | `zh-Hans` |
| `Und`, with `primary = en`, `secondary = zh-Hans` | `en` (`Und` must not match English) |

## Step 3: `internal/config`

Files: `duration.go`, `paths.go`, `config.go`.

Implement:

- `Duration` wrapping `time.Duration` with `UnmarshalJSON` that accepts a JSON string and calls `time.ParseDuration`.
- `XDGDir(getenv func(string) string, envVar, fallback string) string`: returns `$envVar` if it is set, non-empty and absolute; otherwise `$HOME/` + `fallback`. Used for `XDG_CONFIG_HOME` (`.config`) and `XDG_DATA_HOME` (`.local/share`). Never `os.UserConfigDir`.
- Types:

```go
type Config struct {
    PrimaryLang      language.Tag
    SecondaryLang    language.Tag
    FrequentLangs    []language.Tag
    OutsideThreshold float64
    Timeout          time.Duration
    History          bool
    Services         map[string]ServiceConfig
}

type ServiceConfig struct {
    Name    string
    Type    string            // google, deepl, youdao, openai-compatible
    Enabled bool
    Timeout time.Duration      // resolved: service value or top-level value
    Fields  map[string]string  // api_key, app_id, base_url, model, prompt, ...
    Temperature *float64       // openai-compatible only; nil means omit
}
```

- `Load(path string, getenv func(string) string) (*Config, error)`:
    1. Read the file. A missing file returns an error naming the path.
    2. Decode the top level into a raw struct with `Services map[string]json.RawMessage`, then decode each service.
    3. Apply defaults: `outside_threshold` 0.5, `timeout` 10s, `history` true, `enabled` true, `temperature` 0 (distinguish "absent" from explicit `null`, which means omit: decode into `json.RawMessage` first).
    4. Resolve `type`: explicit value, or the service name if it is `google`, `deepl` or `youdao`; otherwise an error.
    5. Apply environment overrides: for every string field present in the file plus the fixed list `api_key`, `app_id`, `app_secret`, `base_url`, `model`, `prompt`, `<SERVICE>_<FIELD>` with both parts upper-cased and every non-alphanumeric character replaced by `_`. The environment wins over the file. Fields that are absent from the file but set in the environment are added.
    6. Validate, returning all problems joined with `errors.Join`.
- Validation rules:
    - `primary_lang` and `secondary_lang` present and parseable; `frequent_langs` parseable.
    - Every configured language maps to a lingua language (`ToLingua != Unknown`). The error message for `no` suggests `nb`/`nn`, and the one for `yue` says Cantonese is unsupported.
    - `primary_lang` and `secondary_lang` do not share a base language.
    - `0 < outside_threshold <= 1`; timeouts positive.
    - At least one enabled service.
    - Required fields per type, checked after env overrides and only for enabled services (unknown `type` and bad timeouts are checked for all services): `google` needs `api_key`; `deepl` needs `api_key`; `youdao` needs `app_id` and `app_secret`; `openai-compatible` needs `base_url` and `model`.
    - Unknown `type` is an error.
- `Candidates() []language.Tag`: `primary`, `secondary`, then `frequent_langs`, deduplicated by lingua language keeping the first occurrence.
- `DefaultPath(getenv) string`: `XDGDir(getenv, "XDG_CONFIG_HOME", ".config") + "/xlate/settings.json"`.

Tests (`config_test.go`, `paths_test.go`, `duration_test.go`), each writing a `settings.json` into `t.TempDir()` and using a map-backed `getenv`:

- `Duration`: `"10s"` and `"1m30s"` decode; `10` (a number) and `"ten"` fail.
- `XDGDir`: set and absolute is used; unset, empty and relative (`"config"`) all fall back to `$HOME/.config`.
- Minimal valid config: defaults applied (0.5, 10s, history true, enabled true, temperature 0).
- `type` inference: `google` key without `type` resolves to `google`; `local-llm` without `type` is an error.
- Two `openai-compatible` services under different names both load.
- `temperature: null` gives `nil`; absent gives `0`; `0.3` gives `0.3`.
- Per-service `timeout` overrides the top-level value.
- Env overrides: `DEEPL_API_KEY` fills a key missing from the file; `LOCAL_LLM_BASE_URL` overrides the file's value for service `local-llm`; a missing required field that the env provides passes validation.
- Each validation rule has a failing case: missing `primary_lang`; `primary_lang: zh-Hans` with `secondary_lang: zh-Hant` (same base); `frequent_langs: ["no"]` with the `nb`/`nn` hint in the message; `outside_threshold` 0 and 1.5; `timeout: "-1s"`; all services disabled; `youdao` without `app_secret`; `type: "bing"`.
- Several problems at once are all reported.
- Missing file: error message contains the path.
- `Candidates`: `primary zh-Hans, secondary en, frequent [ja, en, zh-Hant, fr]` gives `[zh-Hans, en, ja, fr]`.

## Step 4: `internal/langs`, detection

File: `detect.go`.

Put lingua behind a small interface so the decision logic can be tested without loading models:

```go
type Score struct { Lang lingua.Language; Value float64 }

type scorer interface {
    Scores(text string) []Score // sorted descending, as lingua returns them
}

type Detector struct {
    all        scorer // pass 1: FromAllLanguages().WithLowAccuracyMode()
    candidates scorer // pass 2: FromLanguages(candidates...), high accuracy
    list       []language.Tag      // candidate tags in priority order
    threshold  float64
}

func NewDetector(candidates []language.Tag, outsideThreshold float64) *Detector
func (d *Detector) Detect(text string) language.Tag // language.Und if undetectable
```

`Detect` follows the spec exactly:

1. Pass 1. Top score 0: return `Und`. Top language not in the list and score `>= threshold`: return `FromLingua(top)`, then apply the kanji rule.
2. Otherwise pass 2. Return the candidate tag (keeping its configured subtags) for the top language, then apply the kanji rule.
3. Kanji rule: if the result is Chinese, the text contains no hiragana or katakana (`unicode.Hiragana`, `unicode.Katakana`), and Japanese is in the list ahead of Chinese or Chinese is not in the list, return the Japanese candidate tag.

Both lingua detectors are built in `NewDetector`. Building is cheap (microseconds, measured) because lingua loads models lazily on first use.

Tests, part A, decision logic with a fake `scorer` (`detect_test.go`, fast):

| Pass 1 top | Pass 2 top | List | Text | Expected |
| --- | --- | --- | --- | --- |
| all zeros | (not called) | `zh-Hans, en` | `12345` | `Und` |
| German 0.96 | (not called) | `zh-Hans, en` | sentence | `de` |
| German 0.49 | English | `zh-Hans, en` | any | `en` (below threshold) |
| German 0.50 | (not called) | `zh-Hans, en` | any | `de` (threshold is inclusive) |
| English 0.70 (in list) | English | `zh-Hans, en` | any | `en` from pass 2 |
| Sotho 0.25 | English | `zh-Hans, en` | `hello` | `en` |
| Chinese 1.0 | Chinese | `zh-Hans, en, ja` | `東京大学` | `zh-Hans` (Chinese first) |
| Chinese 1.0 | Chinese | `ja, en, zh-Hans` | `東京大学` | `ja` (Japanese first) |
| Chinese 1.0 | Chinese | `en, ja` | `東京大学` | `ja` (Chinese absent from list) |
| Chinese 1.0 | Chinese | `en, fr` | `東京大学` | `zh` (Japanese absent, pass 1 outside language) |
| Chinese 1.0 | Chinese | `ja, en, zh-Hans` | `東京で食べる` | not changed by the kanji rule (has kana) |
| Chinese 1.0 | Chinese | `zh-Hant, en` | `這是繁體中文` | `zh-Hant` (configured subtag kept) |

Also assert that pass 2 is not called when pass 1 decides (the fake records calls).

Tests, part B, real lingua (`detect_lingua_test.go`, skipped with `-short`), list `zh-Hans, en, ja, fr`, threshold 0.5. These pin the behaviour measured during design, so an upgrade of lingua that changes it fails loudly:

| Text | Expected |
| --- | --- |
| `Hallo Welt, wie geht es dir?` | `de` |
| `The quick brown fox jumps over the lazy dog` | `en` |
| `hello`, `chat` | `en` |
| `bonjour` | `fr` |
| `你好`, `這是繁體中文` | `zh-Hans` |
| `食べる`, `東京大学に行く` | `ja` |
| `東京大学` | `zh-Hans` |
| `12345`, `!!!`, `🙂` | `Und` |

Do not assert on `danke` or `die`: their results are a documented limitation, not a contract.

## Step 5: `internal/service`, interface, registry, runner

Files: `service.go`, `registry.go`, `runner.go`, `httputil.go`.

Implement:

- The `Service` interface from the spec.
- `Registry`: `map[string]func(cfg config.ServiceConfig, client *http.Client) (Service, error)` keyed by type. Each adapter package registers itself from `cmd/xlate` (explicit calls, not `init()` side effects), which keeps tests in control of what is registered.
- `Result{Service string; Translation *string; Error *string}` with JSON tags `service`, `translation`, `error`, so nil pointers encode as `null`.
- `Run(ctx, services []Service, timeouts map[string]time.Duration, text string, source, target language.Tag) []Result`: one goroutine per service, each with `context.WithTimeout`; results are written into a slice by index so the output order equals the input order regardless of completion order. Errors are prefixed `name: `; translations are trimmed with `strings.TrimSpace`. A deadline error reads `name: timed out after 10s`. A panicking adapter is recovered and reported as that service's error.
- `httputil.go`: `DoJSON(ctx, client, req, out any) error` shared by adapters. On a non-2xx status it returns `HTTP <status>: <message>`, where the message comes from an adapter-supplied extractor, falling back to the first 200 bytes of the body.

Tests (`runner_test.go`, `httputil_test.go`) with fake services:

- Two services where the second finishes first: output order still follows the input.
- Error prefixing: a fake returning `errors.New("boom")` gives `"svc: boom"`, `Translation == nil`.
- Trimming: `"  你好\n"` becomes `"你好"`.
- Timeout: a fake that blocks on `ctx.Done()` with a 50 ms timeout yields a timeout error while a fast fake still succeeds; the whole `Run` returns in well under a second.
- Panic in one fake becomes an error entry; the others are unaffected.
- JSON encoding of `Result` produces `"translation":null` / `"error":null`.
- `DoJSON` against `httptest.Server`: 200 with valid JSON decodes; 400 with an extractor message gives `HTTP 400: <message>`; 502 with an HTML body gives `HTTP 502: <truncated body>`; invalid JSON on 200 is an error; a cancelled context is an error.

## Step 6: `internal/service/google`

Behaviour per `RESEARCH.md` section 3: `POST {base}/language/translate/v2?key=...`, JSON body `{"q": text, "target": code, "format": "text"}`, plus `"source"` only when the source is not `Und`. Result is `data.translations[0].translatedText`. Error message is `error.message`. The base URL defaults to `https://translation.googleapis.com` and is overridable for tests.

Language mapping: `zh-Hans`/`zh-CN`/`zh` → `zh-CN`, `zh-Hant`/`zh-TW`/`zh-HK` → `zh-TW`, `pt`/`pt-BR` → `pt-BR`, `pt-PT` → `pt-PT`, `he` → `he`, otherwise the base language code.

Tests (`google_test.go`, `httptest.Server` that records the request):

- Request: method POST, path, `key=test-key` in the query, JSON body fields, `format: text`, and no `source` field when the source is `Und`; `source: "en"` when it is `en`.
- Mapping table for target codes (`zh-Hans`, `zh-Hant`, `pt`, `pt-PT`, `ja`, `en-GB` → `en`).
- Success: returns `translatedText`; an apostrophe comes back as `'`, not `&#39;` (the server echoes what it got, proving `format=text` is sent).
- Error: status 400 with `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}` gives `HTTP 400: API key not valid. Please pass a valid API key.`.
- Empty `translations` array is an error.

## Step 7: `internal/service/deepl`

Behaviour per `RESEARCH.md` section 4: `POST {base}/v2/translate`, header `Authorization: DeepL-Auth-Key <key>`, JSON body `{"text": [text], "target_lang": code}` plus `"source_lang"` unless `Und`. Base is `https://api-free.deepl.com` for keys ending in `:fx`, otherwise `https://api.deepl.com`, overridable for tests. Result is `translations[0].text`. Error message is the body's `message`.

Language mapping, source and target differ: source uses the base code upper-cased (`EN`, `ZH`, `PT`, `JA`); target uses `EN-US` for `en`, `EN-GB` for `en-GB`, `ZH-HANS`/`ZH-HANT` by script (inferred script for `zh-CN`/`zh-TW`), `PT-BR` for `pt`/`pt-BR`, `PT-PT` for `pt-PT`, otherwise the upper-cased base code.

Tests (`deepl_test.go`):

- Endpoint choice: `abc:fx` → free host, `abc` → pro host (assert on the resolved base URL, not via the network).
- Request: auth header present, no `auth_key` anywhere, `text` is an array, `source_lang` omitted for `Und`.
- Mapping tables for source and target, including `zh-TW` as a target → `ZH-HANT`.
- Success returns `translations[0].text`.
- Errors: 403 `{"message":"Forbidden"}`, 456 `{"message":"Quota exceeded"}`, 429 with an empty body (falls back to the status line).

## Step 8: `internal/service/youdao`

Behaviour per `RESEARCH.md` section 5: form-encoded `POST {base}/api` with `q`, `from`, `to`, `appKey`, `salt`, `curtime`, `sign`, `signType=v3`, `strict=true`. Result is `translation[0]`. Any `errorCode` other than `"0"` is an error, mapped to a readable message for the common codes (`101`, `102`, `103` "text too long, max 5000 characters", `108`, `113`, `202`, `206`, `207`, `401`, `411`), otherwise `errorCode <n>`.

Separate pure functions for testing:

- `signInput(q string) string`: the truncation rule, counted in runes.
- `sign(appKey, q, salt, curtime, appSecret string) string`: lower-case hex SHA-256.
- `mapLang(t language.Tag) string`: `Und` → `auto`, `zh-Hans` → `zh-CHS`, `zh-Hant` → `zh-CHT`, `pt-*` → `pt`, otherwise the base code.

The adapter takes `now func() time.Time` and `salt func() string` so requests are deterministic in tests.

Tests (`youdao_test.go`):

- `signInput`: a 20-rune string is returned unchanged; a 21-rune string becomes `first10 + "21" + last10`; an emoji string counts each emoji as one rune; and the two long queries from the `sign` table below give exactly the `input` shown there.
- `sign`: fixed vectors with synthetic credentials `appKey = app-id-123`, `appSecret = secret-xyz`, `salt = salt-1`, `curtime = 1700000000`. The expected digests were computed independently of the Go code with `printf '%s' "$appKey" "$input" "$salt" "$curtime" "$appSecret" | shasum -a 256`, with rune counts checked by `wc -m` under a UTF-8 locale. Assert the result is exactly these lower-case strings:

| `q` | Runes | `input` | Expected `sign` |
| --- | --- | --- | --- |
| `hello` | 5 | `hello` | `307082e86d782819f7158db3d8a47546caeb750d5e8866c98620ba68b9bc8715` |
| `The quick brown fox jumps over the lazy dog` | 43 | `The quick 43e lazy dog` | `785d0d9b47e8cf5e34ed9bff2a5d52d392d388031bf24128db8cf6452a2dbead` |
| `今天天气很好我们一起去公园散步吧然后回家吃饭` | 22 | `今天天气很好我们一起22园散步吧然后回家吃饭` | `441d725fe08b22dce2ded13bc5680bf76b6c3df267834600c0eab5f976d4049c` |

  The Chinese row catches byte-based truncation: cutting by bytes would split characters and produce a different digest.
- Request: form fields present with `strict=true`, `signType=v3`, `from=auto` for `Und`, `curtime` from the injected clock, `sign` matching `sign(...)`.
- Success: `{"errorCode":"0","translation":["你好"],"l":"en2zh-CHS"}` returns `你好`.
- Errors: `{"errorCode":"103","l":"en2zh-CHS"}` gives the "text too long" message; `{"errorCode":"999"}` gives `errorCode 999`; HTTP 200 with `errorCode` other than 0 is still an error; empty `translation` array with code 0 is an error.

## Step 9: `internal/service/openai`

Behaviour per `RESEARCH.md` section 6: `POST {base_url}/chat/completions`, `Authorization: Bearer <key>` only when `api_key` is set, body `{"model", "messages": [system, user], "stream": false}` plus `"temperature"` unless it is configured as `null`. The system prompt is the configured `prompt` or the default, with `{source_lang}` and `{target_lang}` replaced by `EnglishName`. Result is `choices[0].message.content`. Error message is `error.message`, with `error.code` decoded as `json.RawMessage`.

Tests (`openai_test.go`):

- Prompt rendering: default prompt with `en` → `zh-Hans` contains `from English to Simplified Chinese`; `Und` renders as `the detected language`; a custom prompt with both placeholders is filled.
- Request: path joins correctly whether `base_url` ends in `/` or not; no `Authorization` header when `api_key` is empty; `temperature` present as `0` by default, `0.3` when set, absent when configured `null`; `stream` is `false`; the user message is the raw query.
- Success returns the content; surrounding whitespace is left for the runner to trim.
- Errors: OpenAI-style `{"error":{"message":"bad model","type":"invalid_request_error","code":"model_not_found"}}`; OpenRouter-style `{"error":{"code":401,"message":"No auth"}}` (numeric `code` must not break decoding); 200 with `"choices":[]`; 200 with `"content":null`; 200 with `"content":""`.

## Step 10: `internal/history`

File: `history.go`.

Implement:

- `Entry{Time time.Time; Query string; SourceLang, TargetLang string; Translations []service.Result}` with the JSON field names from the spec. `Time` encodes as RFC 3339 with the local offset.
- `DefaultPath(getenv) string`: `config.XDGDir(getenv, "XDG_DATA_HOME", ".local/share") + "/xlate/history.jsonl"`.
- `Append(path string, e Entry) error`: `os.MkdirAll(dir, 0o700)`, `os.OpenFile(path, O_APPEND|O_CREATE|O_WRONLY, 0o600)`, marshal the entry, append `\n`, one `Write` call, close.

Tests (`history_test.go`, in `t.TempDir()`):

- First append creates the directory and file; the file has mode `0600` and the directory `0700` (assert after masking with the test's umask, or set `syscall.Umask(0)` inside the test and restore it).
- Two appends give two lines, each valid JSON matching the entry, in order.
- An existing file with mode `0644` keeps that mode after an append.
- Concurrency: 50 goroutines each append a distinct entry; the file has exactly 50 lines, every line decodes, every entry appears once.
- Failure: a path whose parent is a regular file returns an error (the CLI turns it into a warning in step 11).
- `DefaultPath` with `XDG_DATA_HOME` unset, empty and relative falls back under `$HOME/.local/share`.

## Step 11: `cmd/xlate`, the CLI

Files: `main.go` (thin), `run.go`.

`main` calls `os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv, term.IsTerminal(int(os.Stdout.Fd())), defaultRegistry()))`. Everything testable lives in `run`:

1. Parse flags with pflag (`--source_lang/-s`, `--target_lang/-t`, `--services`, `--config`, `--no-history`); interspersed parsing on, so flags may follow the query. Flag errors → stderr, exit 2.
2. Query: more than one positional argument → exit 2 with a hint to quote. None → read all of stdin and strip one trailing newline. Empty after `TrimSpace` → exit 2.
3. Load config (`--config` or `config.DefaultPath`) → exit 2 on error, all validation messages on stderr.
4. Parse `--source_lang` / `--target_lang` with `langs.ParseLang` → exit 2 on error.
5. Select services: `--services` list in the given order (unknown or disabled name → exit 2; duplicates removed), otherwise all enabled services sorted by name. Build each through the registry.
6. Resolve languages: source from the flag, or `Detector.Detect` when `auto` (detector built only in this case, so explicit `-s` skips model loading). Target from the flag, or `SelectTarget`.
7. `service.Run`.
8. Write the output object: `json.MarshalIndent` with two spaces when `isTTY`, otherwise `json.Marshal`; trailing newline; `SetEscapeHTML(false)` so `<`, `>` and `&` stay literal.
9. History: unless `--no-history` or `history: false`, `history.Append`; failure → warning on stderr only.
10. Exit 0 if any result has a translation, otherwise 1.

Tests (`run_test.go`), using a test registry where the `openai-compatible` type is bound to a fake service (configured with a canned translation, error or delay), so config validation of unknown types stays strict, a config file in `t.TempDir()`, `XDG_DATA_HOME` pointing into the temp dir, and `bytes.Buffer` for stdio:

| Case | Expected |
| --- | --- |
| `hello -s en -t ja` (flags after query) | exit 0, `source_lang: en`, `target_lang: ja` |
| `a b` | exit 2, stderr mentions quoting, stdout empty |
| no args, stdin `hello\n` | query is `hello` (fake records it) |
| no args, stdin `\n  \n` | exit 2 |
| `--bogus` | exit 2 |
| missing config file | exit 2, stderr names the path |
| `--services nope` | exit 2 |
| `--services disabledone` | exit 2 |
| `--services b,a` | `translations` order is `b`, `a` |
| no `--services`, enabled `b`, `a`, disabled `c` | order `a`, `b`; `c` absent |
| `-s zh-Hans` with primary `zh-Hans`, secondary `en` | `target_lang: en` |
| `-s de` | `target_lang: zh-Hans` |
| one fake ok, one fake error | exit 0, error entry has `translation: null` and prefixed `error` |
| all fakes error | exit 1, JSON still printed |
| `isTTY` true vs false | indented vs single-line output, same decoded content |
| query `a < b & c` | output contains it literally, not `<` |
| default run | one line appended to the history file, matching the output |
| `--no-history`, and separately `history: false` | no history file created |
| history path not writable | exit code unchanged, warning on stderr |
| `-t auto -s auto` with query `Hallo Welt, wie geht es dir?` (skipped with `-short`) | `source_lang: de`, `target_lang: zh-Hans` |

Run `go test -race ./...` at the end of this step.

## Step 12: build and manual verification

Automated tests cannot reach the real APIs, so finish with a manual pass using real credentials supplied through the environment (`GOOGLE_API_KEY` etc.), not committed anywhere.

- `go build -o xlate ./cmd/xlate`; record the binary size (expected about 125 MB or more) and `/usr/bin/time -l ./xlate -s en -t ja hello` for a baseline without detection, and with detection on a German sentence (expected about 0.2 s and 85 MB on top of the HTTP time).
- For each configured real service: `en` → `zh-Hans`, `zh-Hans` → `en`, `ja` → `zh-Hans`, auto/auto on a German sentence. Check Youdao with `strict=true` and `from=auto` together (unverified in research), and DeepL with the `:fx` key.
- Deliberately break each credential once and check the error messages read well.
- Pipe through `jq` to confirm the compact output is valid: `echo hello | ./xlate | jq .`.
- Resolve the items in the "Unverified / open" section of `RESEARCH.md` that this pass answers, and update `SPEC.md` or the adapters if reality differs.
