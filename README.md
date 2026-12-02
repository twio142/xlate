# xlate

Translate text from the command line with several translation services at once, and get the results as JSON.

```console
$ xlate "Hello, world"
{
  "source_lang": "en",
  "target_lang": "zh-Hans",
  "translations": [
    { "service": "deepl", "translation": "你好，世界", "error": null },
    { "service": "google", "translation": "你好，世界", "error": null }
  ]
}
```

Supported services: Google Cloud Translation, DeepL, Youdao, and any OpenAI-compatible chat API (OpenAI, Ollama, LM Studio, vLLM, OpenRouter, DeepSeek, ...).

## Install

Requires Go 1.26 or later.

```sh
go build -o xlate ./cmd/xlate
```

Move the `xlate` binary somewhere on your `PATH`. It is large (about 146 MB) because it embeds the language-detection models.

## Quick start

1. Create `~/.config/xlate/settings.json`:

    ```json
    {
      "primary_lang": "zh-Hans",
      "secondary_lang": "en",
      "services": {
        "deepl": {}
      }
    }
    ```

2. Provide the API key through the environment (or put `"api_key": "..."` in the file):

    ```sh
    export DEEPL_API_KEY=your-key
    ```

3. Translate:

    ```sh
    xlate "Good morning"
    ```

## Usage

```
xlate [flags] [query]
echo "query" | xlate [flags]
```

The query is a single argument, so quote anything with spaces: `xlate "hello world"`. Passing several words without quotes is an error. Without an argument, `xlate` reads the whole of stdin. Flags can go before or after the query.

| Flag                  | Default                         | Description                                                                                       |
| --------------------- | ------------------------------- | ------------------------------------------------------------------------------------------------- |
| `-s`, `--source_lang` | `auto`                          | Source language code, or `auto` to detect it.                                                     |
| `-t`, `--target_lang` | `auto`                          | Target language code, or `auto` to choose it (see below).                                         |
| `--services`          | all enabled                     | Comma-separated service names, e.g. `deepl,google`. A disabled service named here is used anyway. |
| `--config`            | `~/.config/xlate/settings.json` | Path to the settings file.                                                                        |
| `--no-history`        | off                             | Don't record this translation in history.                                                         |
| `--stream`            | off                             | Print results as they arrive, one JSON event per line (see [Streaming](#streaming)).              |
| `-h`, `--help`        |                                 | Show usage.                                                                                       |

Language codes are BCP 47 tags such as `en`, `ja`, `fr`, `zh-Hans`, `zh-Hant`, `pt-BR`, case-insensitive.

Examples:

```sh
xlate "Bonjour"                      # detect source, pick target automatically
xlate -t ja "Good morning"           # always translate into Japanese
xlate -s en -t de "cat"              # skip detection entirely
xlate --services openai "Hello"      # use one service only
pbpaste | xlate | jq -r '.translations[0].translation'
```

## How the target language is chosen

With `-t auto` (the default):

- Text in your `primary_lang` is translated into `secondary_lang`.
- Anything else is translated into `primary_lang`.

So with `primary_lang: zh-Hans` and `secondary_lang: en`, English, Japanese or German text becomes Chinese, and Chinese text becomes English. Scripts of the same language count as one language: Traditional Chinese text also goes to English.

## How the source language is detected

With `-s auto` (the default), `xlate` detects the language locally, without calling any service. It prefers the languages you configured (`primary_lang`, `secondary_lang`, `frequent_langs`) but still recognises other languages when the text makes them clear:

- A German sentence is detected as `de` even if German is not in your settings.
- Short words are matched against your configured languages only, because single words are too ambiguous to identify among all languages. A German single word such as `danke` may be labelled as one of your languages; add `de` to `frequent_langs` if you translate German often.
- Text written only in kanji (e.g. `東京大学`) could be Chinese or Japanese. `xlate` picks whichever of the two comes first in `primary_lang`, `secondary_lang`, `frequent_langs`. Text containing kana is always Japanese.
- Text with no letters (numbers, punctuation, emoji) is reported as `und` and translated into `primary_lang`.

Detection adds about 0.2 s to a call. Passing `-s` skips it.

## Configuration

The settings file is looked up in this order:

1. `--config <path>`
2. `$XDG_CONFIG_HOME/xlate/settings.json`
3. `~/.config/xlate/settings.json`

Full example:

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
      "model": "gpt-4o-mini",
      "enabled": false
    }
  }
}
```

### Top-level settings

| Setting             | Required | Default | Description                                                                                                                                                                                              |
| ------------------- | -------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `primary_lang`      | yes      |         | Your main language; the usual target.                                                                                                                                                                    |
| `secondary_lang`    | yes      |         | Target for text that is already in `primary_lang`. Must be a different language.                                                                                                                         |
| `frequent_langs`    | no       | `[]`    | Other languages you often translate from. Improves detection.                                                                                                                                            |
| `outside_threshold` | no       | `0.5`   | How confident the quick first look must be (0 to 1) before a language that isn't in your settings is considered. It is reported only if it also beats your languages in the accurate check that follows. |
| `timeout`           | no       | `10s`   | Per-service request timeout, e.g. `5s`, `1m`.                                                                                                                                                            |
| `history`           | no       | `true`  | Record translations in the history file.                                                                                                                                                                 |
| `services`          | yes      |         | The services to use, keyed by a name you choose. At least one must be enabled.                                                                                                                           |

Detection supports 75 languages. A few codes need care: write Norwegian as `nb` or `nn` (not `no`); Cantonese (`yue`) is not supported.

### Services

Every service accepts:

| Field     | Description                                                                                                                  |
| --------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `type`    | `google`, `deepl`, `youdao` or `openai-compatible`. Can be left out when the service is named `google`, `deepl` or `youdao`. |
| `enabled` | `false` to keep a service configured but unused unless named in `--services`. Default `true`.                                |
| `timeout` | Overrides the top-level `timeout` for this service.                                                                          |

Service-specific fields:

| Type                | Fields                                                                                                                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `google`            | `api_key` (Cloud Translation API key)                                                                                                                                                                                     |
| `deepl`             | `api_key`. Free-plan keys end in `:fx` and are detected automatically.                                                                                                                                                    |
| `youdao`            | `app_id`, `app_secret` (from Youdao AI Cloud, 有道智云)                                                                                                                                                                   |
| `openai-compatible` | `base_url` (required), `model` (required), `api_key` (optional for local servers), `temperature` (default `0`; set `null` to leave it out for models that reject it), `prompt` (optional custom system prompt, see below) |

You can configure several `openai-compatible` services under different names, e.g. a local model and a hosted one.

The default prompt is:

```
You are a translation engine. Translate the user's text from {source_lang} to {target_lang}. Output only the translation, with no explanations, quotes, or notes.
```

`{source_lang}` and `{target_lang}` are replaced with English language names such as `Simplified Chinese`.

### Keeping keys out of the file

Any of `api_key`, `app_id`, `app_secret`, `base_url`, `model` and `prompt` can be set through an environment variable named `<SERVICE>_<FIELD>`, upper-cased, with any character other than letters and digits turned into `_`. Environment variables win over the file.

| Service name | Field        | Variable             |
| ------------ | ------------ | -------------------- |
| `deepl`      | `api_key`    | `DEEPL_API_KEY`      |
| `google`     | `api_key`    | `GOOGLE_API_KEY`     |
| `youdao`     | `app_secret` | `YOUDAO_APP_SECRET`  |
| `local-llm`  | `base_url`   | `LOCAL_LLM_BASE_URL` |
| `openai`     | `api_key`    | `OPENAI_API_KEY`     |

Note that this means a service named `openai` or `google` picks up `OPENAI_API_KEY` or `GOOGLE_API_KEY` if you already have them set for other tools.

## Output

`xlate` prints one JSON object. It is indented when printed to a terminal and on one line when piped.

| Field          | Description                                                                       |
| -------------- | --------------------------------------------------------------------------------- |
| `source_lang`  | The given or detected source language (`und` if it could not be detected).        |
| `target_lang`  | The target language used.                                                         |
| `translations` | One entry per service: `service`, `translation` (or `null`), `error` (or `null`). |

Services are queried in parallel. One failing service never stops the others; its entry carries the error instead. Entries are in `--services` order, or alphabetical by name.

Exit codes:

| Code | Meaning                                                                         |
| ---- | ------------------------------------------------------------------------------- |
| `0`  | At least one service returned a translation.                                    |
| `1`  | Every service failed. The JSON is still printed.                                |
| `2`  | Usage or settings error. Nothing is printed to stdout; the reason is on stderr. |

### Streaming

With `--stream`, `xlate` prints one JSON event per line instead, as soon as each is known:

```json
{"type":"start","source_lang":"en","target_lang":"zh-Hans","services":["deepl","openai"]}
{"type":"result","service":"deepl","translation":"你好，世界","error":null}
{"type":"delta","service":"openai","text":"你好"}
{"type":"delta","service":"openai","text":"，世界"}
{"type":"result","service":"openai","translation":"你好，世界","error":null}
```

- `start` comes first and lists the services queried. There is one `result` per service, in the order they finish.
- `delta` events carry the next piece of text from services that support streaming (currently `openai-compatible`). Others send only their `result`.
- A `result` is final: show its `translation` in place of the joined deltas. If it has an `error`, discard any deltas already received for that service.

Exit codes and history are the same as without `--stream`.

## History

Each translation is appended as one JSON line to `~/.local/share/xlate/history.jsonl` (or `$XDG_DATA_HOME/xlate/history.jsonl`). The file is created readable only by you. Turn it off with `"history": false`, or skip one call with `--no-history`.

There is no command to read history; use `jq`:

```sh
jq -r '[.time, .query, .translations[0].translation] | @tsv' ~/.local/share/xlate/history.jsonl | tail
```

The file is never rotated or trimmed.

## Development

```sh
go test ./...          # all tests
go test -short ./...   # skip the slow tests that load detection models
go test -race ./...
```

Tests never call the real APIs. The adapter tests start local HTTP servers, so they need permission to bind a local port.
