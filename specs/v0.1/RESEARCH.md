# xlate implementation research

Verified 2026-11-29 against primary sources (library source at the tagged versions via the GitHub API, the Go module proxy, official vendor docs). Anything that could not be verified is marked **unverified** and collected at the end. Running Go experiments locally was not possible in this session (permission denied for `go mod tidy`), so behavior statements about lingua-go and x/text below are derived from reading their source, not from executing it.

## 1. lingua-go (`github.com/pemistahl/lingua-go`)

### Version and toolchain

- Latest release and latest tag: **v1.4.0**, published 2023-09-05 (`gh api repos/pemistahl/lingua-go/releases`; proxy `@latest` also returns v1.4.0, https://proxy.golang.org/github.com/pemistahl/lingua-go/@latest). `main` is 9 commits ahead of v1.4.0, all dependency bumps touching only `go.mod`, `go.sum`, `.github/workflows/build.yml` (`gh api repos/pemistahl/lingua-go/compare/v1.4.0...main`). No code changes are unreleased.
- Minimum Go: `go 1.18` in `go.mod` at v1.4.0 (https://github.com/pemistahl/lingua-go/blob/v1.4.0/go.mod); README: "Lingua requires at least Go version 1.18." Dependencies: `github.com/shopspring/decimal`, `golang.org/x/exp` (for `slices`, `maps`), `google.golang.org/protobuf`.
- Install: `go get github.com/pemistahl/lingua-go@v1.4.0`.

### API (from `builder.go`, `detector.go`, `confidence.go`, `language.go`, `isocode.go` at v1.4.0)

```go
func NewLanguageDetectorBuilder() UnconfiguredLanguageDetectorBuilder

type UnconfiguredLanguageDetectorBuilder interface {
    FromAllLanguages() LanguageDetectorBuilder
    FromAllSpokenLanguages() LanguageDetectorBuilder
    FromAllLanguagesWithArabicScript() LanguageDetectorBuilder   // also Cyrillic, Devanagari, Latin variants
    FromAllLanguagesWithout(languages ...Language) LanguageDetectorBuilder
    FromLanguages(languages ...Language) LanguageDetectorBuilder        // panics if < 2 languages
    FromIsoCodes639_1(isoCodes ...IsoCode639_1) LanguageDetectorBuilder // panics if < 2 codes
    FromIsoCodes639_3(isoCodes ...IsoCode639_3) LanguageDetectorBuilder
}

type LanguageDetectorBuilder interface {
    WithMinimumRelativeDistance(distance float64) LanguageDetectorBuilder // panics unless 0.0 <= d <= 0.99
    WithPreloadedLanguageModels() LanguageDetectorBuilder
    WithLowAccuracyMode() LanguageDetectorBuilder
    Build() LanguageDetector
}

type LanguageDetector interface {
    DetectLanguageOf(text string) (Language, bool)
    DetectMultipleLanguagesOf(text string) []DetectionResult
    ComputeLanguageConfidenceValues(text string) []ConfidenceValue
    ComputeLanguageConfidence(text string, language Language) float64
}

type ConfidenceValue interface {
    Language() Language
    Value() float64
}
```

Source: https://github.com/pemistahl/lingua-go/blob/v1.4.0/builder.go, https://github.com/pemistahl/lingua-go/blob/v1.4.0/detector.go, https://github.com/pemistahl/lingua-go/blob/v1.4.0/confidence.go

Builder details that matter:

- The `< 2` panic check in `FromLanguages` / `FromIsoCodes639_1` runs **before** de-duplication (`builder.from` calls `removeDuplicateLanguages` afterwards). `FromLanguages(Chinese, Chinese)` passes the check and yields a 1-language detector; `DetectLanguageOf` on it then panics with index out of range (it reads `confidenceValues[1]`). The `Unknown` filter only removes the **first** `Unknown` element. So de-duplicate and reject `Unknown` yourself before calling the builder. (builder.go lines 183-211, detector.go line 146-158)
- `removeDuplicateLanguages` builds the slice from a map, so the detector's internal language order is random; this does not affect results because outputs are sorted (see below).
- Calling any `From...` resets distance, preload, and low-accuracy settings (`builder.from`), so call `With...` after `From...` (the type system already forces this).
- Default minimum relative distance is 0.0.

`ComputeLanguageConfidenceValues` (detector.go lines 267-352):

- Always returns a slice with **one entry per detector language**, never empty, never nil.
- Sorted by value descending; ties broken by `Language` enum value ascending (`confidenceValueSlice.Less`: `if first.Value() == second.Value() { return first.Language() < second.Language() }`).
- Values sum to 1.0 (softmax over the summed n-gram log probabilities: `normalizedProbability := probability.Div(denominator)`), except in the special cases below where one language is 1.0 and the rest 0.0, or all are 0.0.
- Interface doc: "If the language is unambiguously identified by the rule engine, the value 1.0 will always be returned for this language. The other languages will receive a value of 0.0."
- `ComputeLanguageConfidence(text, lang)` just runs the above and returns that language's value, or 0 if the language is not in the detector.

Input with no letters (digits, punctuation, emoji, whitespace, empty string):

- `splitTextIntoWords` is `letters.FindAllString(strings.ToLower(text), -1)` with `letters = regexp.MustCompile(`\p{Han}|\p{Hangul}|\p{Hiragana}|\p{Katakana}|\p{L}+`)` (constant.go). Digits (`\p{N}`), punctuation (`\p{P}`), and emoji (`\p{So}`) are not letters.
- If there are no words: returns every language with value **0.0**, sorted by enum order (so the top entry is e.g. `Chinese` with 0.0 for candidates {zh,en,ja,fr}, since `Chinese` < `English` < `French` < `Japanese` in the enum). It does not return "no result".
- `DetectLanguageOf` on the same input: top two values are equal (0 == 0) so it returns `(Unknown, false)`.
- In low accuracy mode, inputs with fewer than 3 letter characters also return all zeros.

Very short input:

- Rule engine first (`detectLanguageWithRules`): characters from an alphabet used by exactly one detector language decide immediately. Han characters count as `Chinese` unless the word also contains kana (then `Japanese`). Hangul is unique to Korean. So with {zh,en,ja,fr}: any pure-Han text, including Japanese written only in kanji such as "東京" or "日本", is reported as Chinese with confidence 1.0; text containing hiragana/katakana is Japanese with 1.0.
- Latin-script short words (e.g. "ok", "chat", "prologue") fall through to the n-gram models (unigrams through fivegrams when under 120 characters, trigrams only at 120+ characters) and receive softmax values. The README warns that `WithMinimumRelativeDistance` set too high returns `Unknown` for most short texts. Exact confidence numbers for specific short words are **unverified** (could not run code).
- Simplified vs Traditional Chinese: there is a single `Chinese` language (`ZH`), no script distinction. The `zh` model directory contains only `unigrams.pb.bin.zip` (45,867 bytes); `ja` likewise only unigrams (`gh api repos/pemistahl/lingua-go/git/trees/main?recursive=1`). CJK decisions are almost entirely rule-based.

### Supported languages (75) and ISO 639-1 codes

From the `Language` const block and `Language.IsoCode639_1()` in language.go:

Afrikaans AF, Albanian SQ, Arabic AR, Armenian HY, Azerbaijani AZ, Basque EU, Belarusian BE, Bengali BN, Bokmal NB, Bosnian BS, Bulgarian BG, Catalan CA, Chinese ZH, Croatian HR, Czech CS, Danish DA, Dutch NL, English EN, Esperanto EO, Estonian ET, Finnish FI, French FR, Ganda LG, Georgian KA, German DE, Greek EL, Gujarati GU, Hebrew HE, Hindi HI, Hungarian HU, Icelandic IS, Indonesian ID, Irish GA, Italian IT, Japanese JA, Kazakh KK, Korean KO, Latin LA, Latvian LV, Lithuanian LT, Macedonian MK, Malay MS, Maori MI, Marathi MR, Mongolian MN, Nynorsk NN, Persian FA, Polish PL, Portuguese PT, Punjabi PA, Romanian RO, Russian RU, Serbian SR, Shona SN, Slovak SK, Slovene SL, Somali SO, Sotho ST, Spanish ES, Swahili SW, Swedish SV, Tagalog TL, Tamil TA, Telugu TE, Thai TH, Tsonga TS, Tswana TN, Turkish TR, Ukrainian UK, Urdu UR, Vietnamese VI, Welsh CY, Xhosa XH, Yoruba YO, Zulu ZU. Plus the sentinel `Unknown` / `UnknownIsoCode639_1`.

Notable gaps: no generic Norwegian `no` (only `nb` Bokmal and `nn` Nynorsk), no Filipino `fil` (Tagalog `tl` only), no Cantonese.

### Looking up a language by string

```go
// isocode.go (v1.4.0): case-insensitive, returns UnknownIsoCode639_1 if not found
func GetIsoCode639_1FromValue(name string) IsoCode639_1
// language.go: linear scan over AllLanguages(), returns Unknown if not found
func GetLanguageFromIsoCode639_1(isoCode IsoCode639_1) Language

base, _ := tag.Base()                       // x/text: e.g. "zh", "he", "nb"
iso := lingua.GetIsoCode639_1FromValue(base.String())
lang := lingua.GetLanguageFromIsoCode639_1(iso)
if lang == lingua.Unknown { /* not supported by lingua: config validation error */ }
```

`IsoCode639_1.String()` returns upper case ("ZH"); the model loader lower-cases it (`strings.ToLower(language.IsoCode639_1().String())` in `loadProtobufData`). `Language.String()` returns the English constant name ("Chinese"). Use `base.String()` from x/text, which yields the 2-letter code when one exists; `Base.ISO3()` gives the 3-letter code if you prefer `GetIsoCode639_3FromValue`.

### Embedded models and lazy loading

- `//go:embed language-models` followed by `var languageModels embed.FS` in detector.go (lines 37-38). The directory has **327 files totaling 127,960,710 bytes** (about 122 MiB, 128 MB) on `main` (git tree API). They are all compiled into the binary regardless of which languages are used.
- Model caches are **package-level** `sync.Map`s (`unigramModels`, `bigramModels`, `trigramModels`, `quadrigramModels`, `fivegramModels`), shared by every detector instance in the process (detector.go lines 40-44; README section 9.4: "Multiple instances of LanguageDetector share the same language models in memory").
- Lazy loading (default): models are loaded on first use, per language and per n-gram length, only for the languages left after the rule-based filter (`filterLanguagesByRules`) for that particular input, which is a subset of the builder's languages. README: "By default, Lingua uses lazy-loading to load only those language models on demand which are considered relevant by the rule-based filter engine." Each file is a zip of a protobuf, unzipped and unmarshalled into a `map[string]float64` (`loadLanguageModels`). For a short CLI process, input resolved by the rule engine (e.g. pure Han text) loads no models at all.
- Memory: README: high accuracy mode "consumes approximately 1,800 MB of memory if all language models are loaded. In low accuracy mode, memory consumption is reduced to approximately 110 MB." No per-language figure is published. A naive average is about 24 MB per language (1,800 / 75), but model sizes vary widely (English compressed: unigrams 1,171 B, bigrams 14,388 B, trigrams 147,229 B, quadrigrams 711,200 B, fivegrams 1,393,228 B; zh/ja unigrams only). Per-language memory is **unverified**.

### Thread safety

- `languageDetector` is a value type whose fields are read-only after construction; the model maps are stored in `sync.Map`. `loadLanguageModels` does `Load`, then on miss unmarshals and `Store`s, which is not atomic but only risks loading a model twice, not corruption. Stored `map[string]float64` values are only read after being stored. `ComputeLanguageConfidenceValues` itself fans out goroutines per n-gram length. Concurrent use of one detector from multiple goroutines is safe per the code; the README does not use the phrase "thread-safe" explicitly. xlate only needs one detection call per process, so this is moot.

## 2. `golang.org/x/text/language` and `/display`

- Latest: **v0.44.0** (2026-11-09), `go.mod` requires **`go 1.26.0`** (https://proxy.golang.org/golang.org/x/text/@latest, https://github.com/golang/text/blob/v0.44.0/go.mod).

### Parsing

```go
func Parse(s string) (Tag, error)          // = Default.Parse(s)
func (c CanonType) Parse(s string) (Tag, error)
func Make(s string) Tag                     // Parse ignoring the error
func MustParse(s string) Tag
func (t Tag) String() string                // canonical casing: "zh-Hans", "pt-BR", "en-US"
func (t Tag) IsRoot() bool                  // true for "und"
var Und Tag
```

- Case-insensitive: the internal scanner lower-cases input and `String()` re-cases subtags canonically. It also accepts `_` as a separator and rewrites it to `-` (internal/language/parse.go lines 106-107 and 248-249), so `en_us` parses as `en-US`.
- `Default` canonicalization is `Deprecated | Legacy` (language/language.go): deprecated base codes are replaced (e.g. `iw` becomes `he`, `in` becomes `id`), legacy codes normalized. It does **not** apply `Macro` (`cmn` stays `cmn`; use `language.All.Parse` for `cmn` to `zh`) or `SuppressScript` (`en-Latn` stays `en-Latn`). It also does not add or remove a script: `zh-CN` stays `zh-CN`, `zh-Hans` stays `zh-Hans`; they are different `Tag` values.
- `auto` is not a BCP 47 language; check for the literal string `auto` (case-insensitively) before calling `Parse`. Whether `Parse("auto")` returns an error or a tag is **unverified**.

### Base, Script, Region

```go
func (t Tag) Base() (Base, Confidence)
func (t Tag) Script() (Script, Confidence)
func (t Tag) Region() (Region, Confidence)
func (t Tag) Raw() (b Base, s Script, r Region)   // no inference
const ( No Confidence = iota; Low; High; Exact )
```

- `Base()` returns `(base, Exact)` if a language subtag is present; otherwise it infers via likely subtags. Important: for `und`, there is no language subtag, so `Base()` maximizes `und` and returns `en` with `Low` confidence (code: `if tag, err := tt.Maximize(); err == nil && tag.LangID != 0 { return Base{tag.LangID}, c }`). Always check `tag == language.Und` (or `IsRoot()`) before comparing bases, or compare with `Raw()`.
- Compare base languages with `==` on `language.Base` values: `a, _ := t1.Base(); b, _ := t2.Base(); a == b`. `zh-CN`, `zh-Hans`, `zh-TW`, `zh-Hant`, `zh` all have base `zh`.
- `Script()` (language/language.go lines 275-300): explicit script gives `Exact`. Otherwise, if the language has a suppress-script (e.g. `en` to `Latn`, `ja` to `Jpan`) and no region, `High`. Otherwise the script from likely-subtags maximization is returned with `Low`. Chinese has no suppress-script, so `zh` gives `Hans/Low`, `zh-CN` gives `Hans/Low`, `zh-TW` gives `Hant/Low`, `zh-HK` gives `Hant/Low` (per CLDR likely subtags `zh-HK` to `zh-Hant-HK`, **unverified** by running). The confidence value is therefore not useful for distinguishing these; just use the returned script.
- Canonicalizing to the spec's internal form (`zh-CN` to `zh-Hans`, `zh-TW` to `zh-Hant`): for Chinese, compute `s, _ := t.Script()` and rebuild `language.Compose(base, s)` (drop region) or `language.Compose(base, s, region)` if you want to keep region. For other languages keep the parsed tag as is (e.g. `pt-BR`).
- `func (t Tag) Parent() Tag`: doc says the parent of `zh-TW` is `zh-Hant` and of `zh-Hant` is `und`.

### English display names (for the LLM prompt)

```go
import "golang.org/x/text/language/display"
display.English.Languages().Name(tag) // string; "" if unknown
display.English.Tags().Name(tag)
display.Self.Name(tag)                // endonym
```

- `display.English` is a `*Dictionary` (dict.go: `English *Dictionary = &en`). `(*Dictionary).Languages()` and `.Tags()` return a `Namer` whose `Name(x interface{}) string` accepts a `language.Tag`.
- The package's own example (https://github.com/golang/text/blob/v0.44.0/language/display/examples_test.go `ExampleNamer`) with `display.English.Languages()` prints: `en-US` "American English", `en-GB` "British English", `ja` "Japanese", `zh-Hans` "Simplified Chinese", `zh-Hant` "Traditional Chinese", `pt` "Portuguese", `pt-PT` "European Portuguese", `ko` "Korean". `pt-BR` presumably "Brazilian Portuguese" (CLDR), **unverified**.
- `Languages()` names the language (variant-aware); `Tags()` composes language, script, and region names. Use `Languages()` for the prompt.

## 3. Google Cloud Translation v2 (Basic)

- Endpoint: `POST https://translation.googleapis.com/language/translate/v2` (https://cloud.google.com/translate/docs/reference/rest/v2/translate). With an API key, pass `?key=API_KEY` as a query parameter; the docs show a JSON body with the key in the URL (https://cloud.google.com/translate/docs/basic/translating-text).
- Parameters (query or JSON body): `q` (string or array, required, max 128 strings), `target` (required), `source` (optional: "If the source language is not specified, the API will attempt to detect the source language automatically and return it within the response"), `format` (`html` default, or `text`), `model` (`nmt` default), `key`.
- Request:

```http
POST https://translation.googleapis.com/language/translate/v2?key=API_KEY
Content-Type: application/json; charset=utf-8

{"q": "hello, world", "target": "zh-CN", "format": "text"}
```

- Response (https://cloud.google.com/translate/docs/reference/rest/v2/translate):

```json
{"data": {"translations": [{"translatedText": "你好，世界", "detectedSourceLanguage": "en"}]}}
```

  `detectedSourceLanguage` is present only when `source` was omitted; `model` only when `model` was sent.
- Error body is the standard Google API error (https://google.aip.dev/193, https://cloud.google.com/apis/design/errors): `{"error": {"code": 400, "message": "...", "status": "INVALID_ARGUMENT", "details": [...]}}`; `code` is the HTTP status. v2 also typically includes a legacy `errors` array (**unverified**). Quota exceeded gives `403` with message `Daily Limit Exceeded` or `User Rate Limit Exceeded` (https://cloud.google.com/translate/quotas).
- Size limits (https://cloud.google.com/translate/quotas): recommended max 5K code points per request; "Cloud Translation - Basic has a maximum request size of 100K bytes"; larger requests fail with `400 INVALID_ARGUMENT`.
- Language codes (NMT table, https://cloud.google.com/translate/docs/languages): Chinese (Simplified) `zh-CN` or `zh`; Chinese (Traditional) `zh-TW`; Hebrew `iw` or `he`; Portuguese `pt`, Portuguese (Portugal) `pt-PT`, Portuguese (Brazil) `pt-BR`; Filipino `tl`; Norwegian `no`. A second table on that page (another model list) also lists `zh-Hans`, `zh-Hant`, `zh-HK`, `nb`.
- `format=text` is required to avoid HTML-escaped output (`&#39;` etc.) since the default is `html`.

## 4. DeepL API v2

- Endpoints: Free `https://api-free.deepl.com/v2/translate`, Pro `https://api.deepl.com/v2/translate`. "DeepL API Free authentication keys can be identified easily by the suffix ':fx'" (https://developers.deepl.com/docs/getting-started/auth). There are also regional endpoints (https://developers.deepl.com/docs/getting-started/auth navigation, "Regional API Endpoints"), not needed here.
- Auth: header `Authorization: DeepL-Auth-Key <key>`. `auth_key` in query or body is **removed**: deprecated March 2025, obsoleted with a deadline extended to January 15, 2026; such requests now get `403 Forbidden` (https://developers.deepl.com/docs/resources/breaking-changes-change-notices/november-2025-deprecation-of-legacy-auth-methods). Header size limit 16 KiB.
- Body: both `application/json` and `application/x-www-form-urlencoded` accepted (auth page). `text` is a string array in JSON. Request size limit 128 KiB (https://developers.deepl.com/api-reference/translate; OpenAPI spec https://github.com/DeepLcom/openapi/blob/main/openapi.yaml). `source_lang` optional: "If this parameter is omitted, the API will attempt to detect the language of the text and translate it." GET `/translate` is deprecated (March 2025 notice); use POST.

```http
POST https://api-free.deepl.com/v2/translate
Authorization: DeepL-Auth-Key xxxxxxxx:fx
Content-Type: application/json

{"text": ["Hello, world"], "target_lang": "ZH-HANS"}
```

```json
{"translations": [{"detected_source_language": "EN", "text": "你好，世界"}]}
```

  `detected_source_language` is always present; when `source_lang` is given it reflects that value. `billed_characters` only with `show_billed_characters: true`; `model_type_used` only with `model_type`.
- Language codes (https://developers.deepl.com/docs/getting-started/supported-languages): `ZH` "Chinese (unspecified variant)" usable as source and target; `ZH-HANS`, `ZH-HANT` target only; `EN` "English (all variants)" source and target; `EN-US`, `EN-GB` target only; `PT` "Portuguese (unspecified variant)" source and target; `PT-BR`, `PT-PT` target only; `JA`. Docs tooltip: "This language variant can only be used as a target language, not as a source. For example, use EN as the source and EN-GB as the target." So `EN` and `PT` are still accepted as targets; `EN-US` / `PT-BR` remain the explicit choices. Codes are case-insensitive in practice (the OpenAPI `TargetLanguageWrite` enum uses lower case), **unverified** for `/translate`. Live list: `GET /v3/languages`.
- Errors (https://developers.deepl.com/docs/best-practices/error-handling): JSON body with `message` (human-readable) and `code` (machine-readable, where available); log the `X-Trace-ID` header. Status codes: `400` invalid request, `403` authorization failed, `404` not found, `413` request too large, `429` and `529` too many requests, `456` quota exceeded (character quota, cost control, key-level limit), `500`/`503`/`504` temporary.

## 5. Youdao (有道智云) text translation (NMT)

Source for everything here: https://ai.youdao.com/DOCSIRMA/html/trans/api/wbfy/index.html unless noted.

- Endpoint: `https://openapi.youdao.com/api` (from the official JS demo). Rules table: 传输方式 HTTPS, 请求方式 GET/POST, 字符编码 UTF-8, 请求格式 表单 (form, `application/x-www-form-urlencoded`), 响应格式 JSON.
- Parameters (required unless noted): `q` (UTF-8 text), `from` (source, may be `auto`), `to` (target), `appKey` (应用ID), `salt` (random string, UUID recommended), `sign`, `signType=v3`, `curtime` (current UTC Unix timestamp in seconds). Optional: `ext` (`mp3`), `voice` (`0`/`1`), `strict` (`true`/`false`: "是否严格按照指定from和to进行翻译 ... 如果为false，则会自动中译英，英译中。默认为false"), `vocabId`, `domain` (`general` default, `computers`, `medicine`, `finance`, `game`; non-general only zh/en), `rejectFallback`.
- Signing: `sign = sha256(appKey + input + salt + curtime + appSecret)`, `input = q` if its length is at most 20, else `q[:10] + len(q) + q[len-10:]` (decimal length). The official Python 3 demo uses `len(q)` and slicing on `str` (Unicode code points) and `hashlib.sha256(...).hexdigest()` (lower-case hex) over UTF-8 bytes; the JS demo uses `q.length` (UTF-16 code units) and `CryptoJS.SHA256(...).toString(CryptoJS.enc.Hex)` (lower-case hex) (Python demo text: https://ai.youdao.com/DOCSIRMA/html/trans/api/plwbfy/index.html). These agree for BMP text; for astral characters (emoji) they differ. In Go use runes:

```go
func youdaoInput(q string) string {
    r := []rune(q)
    if len(r) <= 20 { return q }
    return string(r[:10]) + strconv.Itoa(len(r)) + string(r[len(r)-10:])
}
sum := sha256.Sum256([]byte(appKey + youdaoInput(q) + salt + curtime + appSecret))
sign := hex.EncodeToString(sum[:]) // lower case
```

- `salt` + `curtime` are used for replay protection; reusing them gives error `207`.
- Response fields: `errorCode` (string, always present, `"0"` on success), `query` (present on success), `translation` (array of strings, present on success), `l` (`"<from>2<to>"`, always present, e.g. `"EN2zh-CHS"`, `"zh-CHS2ja"`), `dict`, `webdict` (`{"url": ...}`), `tSpeakUrl`, `speakUrl`, `isDomainSupport` (only with domain translation). Example:

```json
{"errorCode":"0","query":"good","translation":["好"],"l":"EN2zh-CHS","dict":{"url":"yddict://m.youdao.com/dict?le=eng&q=good"},"webdict":{"url":"http://m.youdao.com/dict?le=eng&q=good"},"tSpeakUrl":"...","speakUrl":"..."}
```

  The current output table does not list `basic`; whether `basic` (dictionary data) is still returned for single words is **unverified**. Errors are reported in `errorCode` with HTTP 200 (implied by the "一定存在" field and the demos; HTTP status on errors **unverified**). The detected source language on `from=auto` can be read from the part of `l` before `2`.
- Error codes (common): `101` missing required parameter; `102` unsupported language; `103` text too long; `104` unsupported API type; `105` unsupported sign type; `108` invalid appKey; `110` no valid service bound to the app (also returned for TTS URLs without a TTS instance); `111` invalid developer account; `113` `q` empty; `116` invalid `strict`; `202` signature check failed (usually encoding; ensure UTF-8); `203` IP not in allowlist; `205` platform type mismatch; `206` invalid timestamp; `207` replayed request; `301` dictionary lookup failed; `302` translation failed; `303` other server error; `304` translation failed; `401` account in arrears; `411` rate limited; `412` long requests too frequent.
- Limits: 单次查询最大字符数 5000; 每小时最大查询次数 100万; 每小时最大查询字符数 120万. FAQ: one Chinese character, Latin letter, or punctuation mark counts as one character; keep each request under 5000 characters; emoji are not supported and the original text is returned untranslated (https://ai.youdao.com/DOCSIRMA/html/trans/faq/wbfy/).
- Language codes (selection; all with auto-detect Y): `ar`, `de`, `en`, `es`, `fr`, `hi`, `id`, `it`, `ja`, `ko`, `nl`, `pt`, `ru`, `th`, `vi`, `zh-CHS` (简体中文), `zh-CHT` (繁体中文), `af`, `az`, `be`, `bg`, `bn`, ...; `am` has no auto-detect. FAQ says 111 languages including dialects. There is a single `pt` (no BR/PT split).

## 6. OpenAI Chat Completions and compatible servers

Source: OpenAI OpenAPI spec https://github.com/openai/openai-openapi (`openapi.json`, pushed 2026-11-27) and https://platform.openai.com/docs/api-reference/chat/create.

- `POST {base_url}/chat/completions`, `Authorization: Bearer <api_key>`, `Content-Type: application/json`.

```json
{"model": "gpt-4o-mini", "temperature": 0, "stream": false,
 "messages": [{"role": "system", "content": "You are a translation engine. ..."},
              {"role": "user", "content": "hello, world"}]}
```

- `temperature`: number 0 to 2, default 1, nullable (`CreateModelResponseProperties`). The `developer` role exists for newer OpenAI models; `system` remains valid and is what compatible servers expect.
- Response: `choices[]` items have `index`, `message`, `finish_reason`, `logprobs`. `message.content` is `string | null` (`ChatCompletionResponseMessage.content` is `anyOf: [string, null]`); it can be null, e.g. refusals (`message.refusal`) or tool calls. Treat null or empty content as an error.

```json
{"id":"chatcmpl-...","object":"chat.completion","model":"gpt-4o-mini",
 "choices":[{"index":0,"message":{"role":"assistant","content":"你好，世界"},"finish_reason":"stop"}],
 "usage":{"prompt_tokens":30,"completion_tokens":5,"total_tokens":35}}
```

- Error body: `ErrorResponse = {"error": Error}` with `Error` required fields `type` (string), `message` (string), `param` (string|null), `code` (string|null). Decode `code` as `json.RawMessage` because OpenRouter sends a number (below).
- Streaming (v2): with `"stream": true` the response is SSE; each event is a `data: {ChatCompletionChunk JSON}` line followed by a blank line, chunks carry `choices[].delta.content`, and the stream ends with `data: [DONE]`. With `stream_options: {"include_usage": true}` an extra chunk with empty `choices` and `usage` is sent "before the `data: [DONE]` message" (API reference). Chunks may contain an `obfuscation` field by default.
- Ollama (https://docs.ollama.com/api/openai-compatibility): base `http://localhost:11434/v1/`; API key "required but ignored" by the SDK (raw HTTP can omit the header); supports `model`, `messages`, `temperature`, `stream`, `stream_options`, `top_p`, `max_tokens`, `reasoning_effort`, etc.
- LM Studio (https://lmstudio.ai/docs/developer/openai-compat): base `http://localhost:1234/v1`, no key needed; `model` must be the model identifier shown in LM Studio.
- vLLM (https://github.com/vllm-project/vllm/blob/main/docs/serving/online_serving/openai_compatible_server.md): base `http://localhost:8000/v1`; key only enforced if started with `--api-key` / `VLLM_API_KEY`; chat requires a model with a chat template; by default the model's `generation_config.json` supplies sampling defaults, so sending `temperature: 0` explicitly matters; `user` is ignored.
- OpenRouter (https://openrouter.ai/docs/api/reference/errors-and-debugging): errors are `{"error": {"code": <number>, "message": string, "metadata"?: object}}`; in streaming mode, an error after `200 OK` has been sent arrives in the body/SSE with status still 200.
- DeepSeek (https://api-docs.deepseek.com/, https://api-docs.deepseek.com/guides/thinking_mode): OpenAI-compatible base `https://api.deepseek.com`; current models listed as `deepseek-flash`, `deepseek-v4-pro`; thinking mode is **on by default** and "does not support the `temperature`, `presence_penalty`, or `frequency_penalty` parameters ... setting these parameters will not trigger an error but will also have no effect"; chain of thought is returned in `message.reasoning_content` beside `content`. Disable with `{"thinking": {"type": "disabled"}}` for faster translation.

## 7. Go platform details

### Go version

- Current stable: **go1.27.4**; previous supported line go1.26.11 (https://go.dev/dl/?mode=json). x/text v0.44.0 and x/term v0.48.0 both require `go 1.26.0`, so the module's `go` directive must be at least 1.26.

### XDG paths (do not use `os.UserConfigDir`)

- `os.UserConfigDir` on darwin returns `$HOME/Library/Application Support`; only the generic Unix branch consults `$XDG_CONFIG_HOME` (https://github.com/golang/go/blob/go1.27.4/src/os/file.go lines 557-595). There is no `UserDataDir` in the standard library.
- XDG spec (https://specifications.freedesktop.org/basedir-spec/latest/): "If `$XDG_CONFIG_HOME` is either not set or empty, a default equal to `$HOME/.config` should be used"; same for `$XDG_DATA_HOME` with `$HOME/.local/share`; "If an implementation encounters a relative path in any of these variables it should consider the path invalid and ignore it"; create missing directories with `0700` and do not change permissions of existing ones.

```go
func xdgDir(envVar, fallback string) (string, error) {
    if d := os.Getenv(envVar); d != "" && filepath.IsAbs(d) {
        return d, nil
    }
    home, err := os.UserHomeDir() // $HOME on unix/darwin
    if err != nil { return "", err }
    return filepath.Join(home, fallback), nil
}
// config: xdgDir("XDG_CONFIG_HOME", ".config") + "/xlate/settings.json"
// data:   xdgDir("XDG_DATA_HOME", ".local/share") + "/xlate/history.jsonl"
```

### TTY detection

- Use `golang.org/x/term` (v0.48.0): `func IsTerminal(fd int) bool` (https://github.com/golang/term/blob/v0.48.0/term.go); call `term.IsTerminal(int(os.Stdout.Fd()))`. On darwin it is an `ioctl(TIOCGETA)` check (**unverified** at that exact version, long-standing implementation).
- `fi, _ := os.Stdout.Stat(); fi.Mode()&os.ModeCharDevice != 0` is a weaker check: it is true for any character device, including `/dev/null`, so `xlate > /dev/null` would be treated as a terminal. Prefer `term.IsTerminal`.

### Flag parsing

- `github.com/spf13/pflag` latest **v1.1.0** (2026-10-29, `go 1.12`; https://proxy.golang.org/github.com/spf13/pflag/@latest). `StringVarP(p *string, name, shorthand string, value string, usage string)`; `BoolVar` for `--no-history`. The default normalize func is identity, so underscore names like `source_lang` work as-is (`SetNormalizeFunc` could additionally accept `--source-lang`). pflag parses flags interspersed with positional args by default (`xlate hello -t ja` works); use `flag.Args()` for the query. Use `pflag.NewFlagSet(name, pflag.ContinueOnError)` to map parse errors to exit code 2; `pflag.ErrHelp` for `-h`.

```go
fs := pflag.NewFlagSet("xlate", pflag.ContinueOnError)
fs.StringVarP(&src, "source_lang", "s", "auto", "source language or auto")
fs.StringVarP(&tgt, "target_lang", "t", "auto", "target language or auto")
fs.StringVar(&services, "services", "", "comma-separated service names")
fs.StringVar(&cfgPath, "config", "", "path to settings.json")
fs.BoolVar(&noHistory, "no-history", false, "do not write history")
```

- Stdlib `flag`: bind two names to one variable with `flag.StringVar(&src, "source_lang", "auto", ...)` and `flag.StringVar(&src, "s", "auto", ...)`; both `-s` and `--s` are accepted. Stdlib parsing stops at the first non-flag argument (https://pkg.go.dev/flag: "Flag parsing stops just before the first non-flag argument"), so `xlate hello -t ja` would treat `-t ja` as query text. pflag avoids this.

### JSONL append

```go
if err := os.MkdirAll(dir, 0o700); err != nil { ... }        // mode applies only to dirs it creates
f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) // mode only on create, minus umask
line, _ := json.Marshal(entry); line = append(line, '\n')
_, err = f.Write(line)  // one Write call for the whole line
cerr := f.Close()
```

- POSIX `write(2)`: "If the O_APPEND flag of the file status flags is set, the file offset shall be set to the end of the file prior to each write and no intervening file modification operation shall occur between changing the file offset and the write operation" (https://pubs.opengroup.org/onlinepubs/9799919799/functions/write.html). So concurrent invocations each append at the end without overwriting each other, provided each line goes out in one `write(2)`.
- Go's `(*os.File).Write` loops until all bytes are written (`internal/poll.(*FD).Write`, https://github.com/golang/go/blob/go1.27.4/src/internal/poll/fd_unix.go line 365 onward), so a short write would be continued by a second syscall that could interleave with another process. Short writes on local regular files are not expected in practice; on NFS O_APPEND atomicity is not guaranteed. Build the full line in memory and call `Write` once; do not use a `bufio.Writer` or `json.Encoder` directly on the file unless it flushes exactly once. Neither mode argument changes the permissions of an existing directory or file; `os.Chmod` if strict enforcement is wanted.

### Per-type service config

```go
type rawConfig struct {
    PrimaryLang        string                     `json:"primary_lang"`
    SecondaryLang      string                     `json:"secondary_lang"`
    FrequentLangs      []string                   `json:"frequent_langs"`
    DetectionThreshold *float64                   `json:"detection_threshold"`
    Timeout            *Duration                  `json:"timeout"`
    History            *bool                      `json:"history"`
    Services           map[string]json.RawMessage `json:"services"`
}
// For each service: first unmarshal into struct{Type string; Enabled *bool; Timeout *Duration}
// to choose the adapter, then unmarshal the same RawMessage into the adapter's own struct.
// For env overrides, unmarshal into map[string]any (or map[string]json.RawMessage),
// overwrite string fields, then re-marshal before the typed decode. Use
// json.Decoder.DisallowUnknownFields if unknown keys should be config errors.
```

### Durations from JSON

- `time.Duration` is an `int64` of nanoseconds and implements neither `json.Unmarshaler` nor `encoding.TextUnmarshaler` (https://pkg.go.dev/time#Duration), so `"10s"` fails to decode into it with encoding/json v1. Wrap it:

```go
type Duration struct{ time.Duration }
func (d *Duration) UnmarshalJSON(b []byte) error {
    var s string
    if err := json.Unmarshal(b, &s); err != nil { return fmt.Errorf("duration must be a string like \"10s\": %w", err) }
    v, err := time.ParseDuration(s)
    if err != nil { return err }
    if v <= 0 { return fmt.Errorf("duration must be positive") }
    d.Duration = v
    return nil
}
```

## Spec discrepancies

1. **lingua never returns "no result".** Spec: "if lingua returns no result (e.g. the query is only digits or punctuation), `source_lang` is `und`." `ComputeLanguageConfidenceValues` always returns every candidate; for input without letters all values are 0.0 and the top entry is simply the lowest enum value (e.g. `Chinese`). Fix: state "if the top confidence is 0 or below `detection_threshold`, `source_lang` is `und`", and validate `detection_threshold` as `0 < t <= 1` so a threshold of 0 cannot accept a zero-confidence result.
2. **`language.Und.Base()` returns `en`.** x/text infers `en` (confidence `Low`) for `und`. With `primary_lang: "en"` a naive base comparison would send undetected text to `secondary_lang`. Fix: add to Target selection "`und` never matches `primary_lang`; implementations must test for `language.Und` before comparing bases (or compare `Raw()` bases)."
3. **Kanji-only Japanese is detected as Chinese at confidence 1.0.** lingua's rule engine assigns every Han character to Chinese unless the word contains kana. With `ja` in the candidate set, "東京" yields Chinese 1.0, which clears any threshold. Fix: document as a known limitation and include such a sample in the detection tests as an expected-Chinese case rather than a failing one.
4. **Builder panics and de-duplication.** `FromLanguages` checks `len >= 2` before de-duplicating, and drops only the first `Unknown`. Spec step 2 relies on validation for "at least two"; that guarantee holds only if the implementation de-duplicates by base and rejects unsupported languages before calling the builder. Fix: say "deduplicate the candidate set by lingua `Language` and fail validation for any language mapping to `lingua.Unknown` before building".
5. **Languages lingua does not support.** "Every configured language must be supported by lingua-go" rejects `no` (lingua has only `nb`/`nn`), `fil` (only `tl`), `yue`, and anything outside the 75. Worth calling out in the spec since Norwegian users commonly write `no`. x/text canonicalizes `iw` to `he` and `in` to `id` on parse, so those are fine.
6. **Google mapping for Portuguese.** Spec maps `pt-BR` to `pt`. Google NMT supports `pt-BR` and `pt-PT` explicitly (https://cloud.google.com/translate/docs/languages); mapping `pt-PT` to `pt` would produce Brazilian Portuguese. Fix: map `pt-BR` to `pt-BR` (or `pt`), `pt-PT` to `pt-PT`, bare `pt` to `pt`.
7. **Google error example.** The spec's example `google: HTTP 403: API key not valid` likely has the wrong status: an invalid key is generally reported as `400 INVALID_ARGUMENT` with message "API key not valid. Please pass a valid API key." (**unverified**; 403 is documented for quota errors). Fix: change the example to `HTTP 400`, or use a quota message for the 403 example.
8. **DeepL `EN`/`PT` targets.** Spec maps `en` to target `EN-US`. That is fine, but `EN` and `PT` are still accepted target codes ("unspecified variant"); no change needed. Consider mapping `en-GB` to `EN-GB`, `pt-PT` to `PT-PT`, bare `pt` to `PT-BR` or `PT` explicitly in the table.
9. **Youdao `strict`.** Default `strict=false` means "自动中译英，英译中", so Youdao may ignore `to` for zh/en pairs. Fix: send `strict=true` when the target is explicit. How `strict=true` combines with `from=auto` is **unverified**; test it.
10. **Youdao "characters".** Spec says "at most 20 characters ... first 10 characters + its length". Make it precise: Unicode code points (the official Python demo), lower-case hex SHA-256 of the UTF-8 bytes. Also note emoji are unsupported by Youdao (returned untranslated per FAQ), so code points vs UTF-16 rarely matters.
11. **Youdao limit.** "about 5000 characters" is exactly 5000 characters per request (单次查询最大字符数 5000); error code `103` if exceeded.
12. **OpenAI `content` may be null; error `code` type varies.** Spec: "The result is the first choice's message content." Fix: treat missing choices, null or empty content as an error entry; decode `error.code` as raw JSON (string for OpenAI, number for OpenRouter).
13. **`temperature: 0` is not honored everywhere.** DeepSeek thinking mode (on by default) silently ignores `temperature`; some OpenAI reasoning models are commonly reported to reject non-default temperature (**unverified**). Fix: make `temperature` an optional per-service field (default 0, allow omission), and note that reasoning models may return slower answers.
14. **XDG defaults.** Spec says only "defaulting to `$HOME/.config`". Per the XDG spec the default also applies when the variable is empty, and relative paths must be ignored. `os.UserConfigDir` cannot be used on macOS. Fix: one sentence in Configuration/Location and History.
15. **Stdlib `flag` stops at the first positional argument.** With `flag`, `xlate hello -t ja` treats `-t ja` as part of the query. Fix: require pflag (interspersed parsing) rather than "flag (or pflag)". Also specify how multiple positional args are handled (e.g. join with a single space, or usage error if more than one).
16. **Duration in JSON.** `"timeout": "10s"` needs a custom type; `time.Duration` decodes only integers (nanoseconds). Implementation note, plus specify that non-positive durations are a config error.
17. **TTY detection.** Specify `term.IsTerminal` (adds `golang.org/x/term` to the dependency list); the `ModeCharDevice` check misclassifies `/dev/null`.
18. **Binary size wording.** The models are 127,960,710 bytes (about 122 MiB / 128 MB) across 327 files; "about 122 MB" should read "about 122 MiB (128 MB)". Lazy loading also loads only languages surviving lingua's per-input rule filter, so the memory claim in the spec is accurate (or better).
19. **Minimum Go version.** Not stated in the spec. x/text v0.44.0 and x/term v0.48.0 require Go 1.26; current stable is 1.27.4. Fix: state `go 1.26` or later.
20. **History file modes.** `0700`/`0600` only apply when creating, and are reduced by umask. If the spec wants them enforced on existing files, it must say to `chmod`.

## Unverified / open

- Exact lingua confidence values for short Latin-script inputs ("ok", "chat", "hi") with candidates {zh, en, ja, fr}; could not execute Go in this session. Recommend a quick test before fixing `detection_threshold`'s default of 0.5.
- lingua per-language memory use (only the README's 1,800 MB all-languages / 110 MB low-accuracy figures exist).
- `language.Parse("auto")` behavior (error vs tag); handle `auto` before parsing regardless.
- `zh-HK` script inference (`Hant` expected from CLDR likely subtags) and the English name for `pt-BR` ("Brazilian Portuguese" expected) were not executed.
- Google: HTTP status for an invalid API key (believed 400), presence of the legacy `errors` array in v2 error bodies, and whether `detectedSourceLanguage` reports Hebrew as `iw` or `he`.
- DeepL: case-insensitivity of `target_lang`/`source_lang` on `/v2/translate`; behavior of bare `EN` as target (which variant is produced).
- Youdao: whether HTTP status is always 200 on API errors; whether `basic` is still returned for single words; how `strict=true` interacts with `from=auto`; server-side length counting for astral characters (Python demo uses code points, JS demo uses UTF-16 units).
- OpenAI: the exact current rule for reasoning models rejecting `temperature` (not confirmed in the fetched docs); whether Ollama `/v1` returns thinking text inside `content` (e.g. `<think>` tags) for thinking models without explicit `reasoning_effort`.
- x/term `IsTerminal` implementation detail on darwin at v0.48.0 (ioctl name) was not read; the API signature was.
