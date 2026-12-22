---
id: 0009
title: "Оптимизировать быстрый путь и интерфейсы Go"
status: blocked
priority: low
created: 2026-03-27
---

## Зачем

Чтобы короткие проверки не создавали лишних объектов.

## Что сделать

Оптимизировать быстрый путь и интерфейсы Go. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task9.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# ТЗ: Мажорный релиз `guardy` v2 (Performance, Go Idioms & LLM Era)

**Статус:** Updated for Execution
**Тип:** Tech Debt / Architecture / Feature Release
**Релиз:** `v2`
**Решение по объёму:** выполняются все фазы, без отложенных частей
**Цель:** устранить узкие места Fast Path, довести публичный API до идиоматичного Go v2-уровня и расширить библиотеку для безопасного JSON-streaming, reversible redaction и observability.

---

## 0.1. Decision Record (утверждено)

Ниже зафиксированы решения, принятые до начала реализации. Эти пункты больше не считаются открытыми вопросами.

- `Code` и `Severity` становятся частью `guardy.Report`.
  - **Причина:** rule code и severity нужны для Enterprise-мониторинга, алертинга и OTel-фильтрации.
- `PIIMasking` переименовывается в `PIIValidator`, фабрика в `NewPIIValidator`.
  - **Причина:** действие masking является лишь частным случаем `ActionRedact`, а сам компонент является валидатором.
- Multi-turn support реализуется строго в стиле BYOT через generic adapters.
  - **Причина:** `guardy` не должен навязывать собственный `Message`-тип и не должен зависеть от чужих message schemas.
- Захват сырых payload'ов в telemetry/spans делается только как явный `opt-in`.
  - **Причина:** secure-by-default для PII/compliance сценариев.
- Фаза 3.5 включает только контракт, адаптер и mock/dummy implementation.
  - **Причина:** реальные ONNX/FAISS/CGO-интеграции не входят в scope этого репозитория и должны жить отдельно.

---

## 0. Актуализация ТЗ под текущее состояние репозитория

Перед реализацией учитывать фактическое состояние кода:

- Ядро `guardy` уже реализовано как generic API: `Validator[T]`, `Pipeline[T]`, `RunResult[T]`, `Map`, `GuardWriter`, `Guard`.
- Базовая архитектура из [`task7`](./task7.md) уже есть в коде и должна сохраняться: BYOT, two-phase pipeline, изоляция тяжёлых зависимостей от корневого `go.mod`.
- `Pipeline.Use(...)` сейчас мутирует `middlewares`, `fastPathWrapped`, `slowPathWrapped` в [`pipeline.go`](pipeline.go), а README прямо предупреждает, что этот API не потокобезопасен.
- В [`mapper.go`](mapper.go) `MutatedText` очищается вручную через пересборку `Report`, что хрупко для будущего расширения структуры отчёта.
- В [`ext/wordlist.go`](ext/wordlist.go) регулярки компилируются в рантайме не только в `replaceWordsInText`, но и в allowlist-redaction path через `regexp.MustCompile` внутри `replaceAllowlistViolations`.
- В [`stream.go`](stream.go) уже реализованы UTF-8 safety, overlap-защита на границах чанков и fallback по `maxChunkSize`; это поведение нельзя потерять при рефакторинге.
- Конструкторы [`ext/length.go`](ext/length.go), [`ext/regex.go`](ext/regex.go), [`ext/wordlist.go`](ext/wordlist.go) принимают `action` и `code`, но `code` сегодня не доходит до `Report` и фактически является dead metadata.
- `PIIMasking` и `NewValidatorFromStruct` уже используются в README, examples и тестах, поэтому переименование затронет не только код, но и всю документацию/примеры.
- `ext/jsonschema` уже вынесен в отдельный модуль. Для OTel и возможных ML-интеграций нужно сохранить тот же принцип изоляции зависимостей.

Из этого следует:

- Фазы ниже должны включать не только код, но и миграцию API, тестов, README, `example_test.go` и примеров из `examples/`.
- Любые новые тяжёлые зависимости нельзя тянуть в корневой модуль `github.com/skosovsky/guardy`.

---

## Фаза 1. Устранение критических багов и легаси (Hotfixes & Tech Debt)

Эта фаза не должна менять пользовательское поведение библиотеки, кроме исправления дефектов и устранения race-prone API.

### 1.1. Оптимизация `Wordlist` (критический hot path)

- **Файл:** `ext/wordlist.go`
- **Проблема:** регулярные выражения компилируются в рантайме при redaction-ветках.
- **Текущее место деградации:**
  - `replaceWordsInText`
  - `replaceAllowlistViolations`
- **Действие:**
  - Перенести подготовку всех regex-структур в `NewWordlist`.
  - Хранить прекомпилированные matcher'ы в `Wordlist`.
  - Исключить любые вызовы `regexp.Compile`/`regexp.MustCompile` из hot path `Validate`.
  - При построении паттернов использовать детерминированный порядок слов (например, сортировку), чтобы результат был стабилен для бенчмарков и тестов.
  - Не сломать текущие сценарии:
    - blocklist match
    - allowlist match
    - lowercase mode
    - formatting-preserving redact
    - punctuation bypass protection

### 1.2. Иммутабельность `Pipeline` (защита от race conditions)

- **Файлы:** `pipeline.go`, `pipeline_test.go`, README
- **Проблема:** `Use(mw ...ValidatorMiddleware[T])` сейчас мутирует уже собранный pipeline.
- **Действие:**
  - Изменить контракт `Use` на immutable-builder style: метод должен возвращать новый `*Pipeline[T]`.
  - Исходный pipeline после `NewPipeline(...)` должен оставаться неизменным.
  - При клонировании копировать:
    - `fastPath`
    - `slowPath`
    - `middlewares`
    - `observer`
  - Wrapped chains должны пересобираться только для нового экземпляра.
  - Обновить документацию: предупреждение про небезопасный `Use()` должно исчезнуть.

### 1.3. Явное клонирование `Report`

- **Файлы:** `guardy.go`, `mapper.go`
- **Проблема:** ручная пересборка `Report` в `Map` не масштабируется при расширении структуры.
- **Действие:**
  - Добавить явные методы копирования `Report`:
    - `Clone()`
    - `CloneWithoutState()` или эквивалент с тем же смыслом
  - В `mapper.go` убрать ручной литерал `Report{...}` и использовать новый API.
  - Смысл `CloneWithoutState`: убрать только runtime-state поля, которые относятся к внутреннему `U`, а не к внешнему `T`.

---

## Фаза 2. Идиоматичный Go и Clean Break API

Это осознанные breaking changes для релиза `v2`. Все переименования и изменения сигнатур должны сопровождаться обновлением примеров, README и migration guide.

### 2.1. Strict Functional Options + нормализация rule metadata

- **Файлы:** `ext/wordlist.go`, `ext/length.go`, `ext/regex.go`, `guardy.go`, README, examples
- **Проблема:** конструкторы смешивают обязательные позиционные аргументы и конфигурационные параметры.
- **Дополнительная проблема:** поле `code` хранится в валидаторах, но сейчас не является частью публичного результата.
- **Действие:**
  - Ввести общий конфиг для валидаторов `ext`, например `RuleConfig`.
  - Ввести единый тип опций, например `ValidatorOption func(*RuleConfig)`.
  - Оставить в позиционных аргументах только уникальные обязательные параметры:
    - `Wordlist`: список слов и режим
    - `Regex`: паттерн
    - `Length`: `min/max`
  - Базовые rule-параметры перенести в options:
    - `Action`
    - `Code`
    - `Reason`
    - `Severity`
  - Расширить `guardy.Report`, чтобы эти поля реально доходили до пользователя, middleware и telemetry.
  - Значения по умолчанию должны быть пригодны для production:
    - `Action`: `guardy.ActionBlock`, если валидатор не является intrinsically redacting-only
    - `Code`: пустое значение допустимо, но для built-in validators рекомендуется meaningful default
    - `Severity`: должна задаваться из опции/дефолта и не теряться при Pass/Block/Redact/Retry
  - Обновить `MustRegex`, `MustLength` и все примеры использования.

### 2.2. Стандартизация нейминга

- **Действие:**
  - Переименовать `PIIMasking` в `PIIValidator`.
  - Переименовать `NewPIIMasking` в `NewPIIValidator`.
  - Переименовать связанные option-типы/функции в том же стиле.
  - Переименовать `NewValidatorFromStruct` в `NewJSONSchemaValidatorFromStruct`.
  - Переименовать `StreamOption` в `GuardWriterOption`.
- **Обязательные точки обновления:**
  - README
  - `example_test.go`
  - `examples/*`
  - все unit tests
  - package docs (`ext/doc.go` и комментарии экспортируемых API)

### 2.3. Рефакторинг `GuardWriter`: splitters вместо God Object

- **Файлы:** `stream.go`, `stream_test.go`
- **Действие:**
  - Выделить логику поиска границ в отдельные splitters.
  - Базовый режим оформить через `SemanticSplitter`.
  - `GuardWriter` должен отвечать только за:
    - orchestration записи
    - запуск pipeline
    - контекст/timeout
    - запись результата в downstream writer
  - При переходе на `bufio.Scanner` или аналогичный split-based дизайн обязательно сохранить текущие свойства:
    - UTF-8 safe boundaries
    - защита от bypass через overlap/tail-carry
    - `chunkSize` как preferred boundary
    - `maxChunkSize` как hard cap для delimiterless input
    - корректное поведение при `ActionPass`, `ActionRedact`, `ActionBlock`, `ActionRetry`
  - Если используется `bufio.Scanner`, явно настраивать размер buffer/token limit и покрыть это тестами.

---

## Фаза 3. Фичи для Enterprise LLM / Agentic Runtime

### 3.1. Поддержка JSON Streaming в `GuardWriter`

- **Проблема:** текущий boundary-based splitting ломает streaming JSON/tool-calls.
- **Действие:**
  - Добавить отдельный splitter `JSONAwareSplitter` или опцию выбора splitter'а.
  - Splitter должен учитывать:
    - `{}` и `[]`
    - строки в кавычках
    - escaped quotes `\"`
    - pretty-printed JSON c переводами строк
  - Чанк нельзя отдавать в pipeline, пока JSON-фрагмент структурно не завершён.
  - Обязательно покрыть кейсы:
    - streaming `tool_calls.arguments`
    - массив JSON-объектов
    - JSON со строками, содержащими `{`, `}`, `[` , `]`, `,`, `:`

### 3.2. Token Vault (двухстороннее redaction/unredaction)

- **Файлы:** новый `ext/token_vault.go` или эквивалентный пакет в `ext`
- **Действие:**
  - Реализовать потокобезопасный интерфейс `TokenVault`.
  - Поддержать как минимум in-memory реализацию для тестов и reference usage.
  - Интерфейс должен быть минимальным и storage-agnostic:
    - `Store(original string) (token string)`
    - `Restore(token string) (original string, ok bool)`
  - Добавить опциональную интеграцию в `Wordlist` и `PIIValidator`.
  - Добавить option-style подключение vault, например `WithTokenVault(...)`.
  - Если vault подключен, redaction должна генерировать не общий `[REDACTED]`, а стабильный reversible token.
  - Добавить обратную операцию:
    - helper/adapter для обхода текста и восстановления токенов
    - и/или отдельный validator/helper `Unredact`
  - Vault по умолчанию должен быть request/session-scoped, а не глобальным singleton.
  - Покрыть тестами:
    - concurrent access
    - repeated token reuse
    - multiple identical values
    - restore after LLM response

### 3.3. Observability "из коробки" (`ext/guardyotel`)

- **Важно:** OTel-зависимости не должны попадать в корневой `go.mod`.
- **Действие:**
  - Создать отдельный пакет или модуль `ext/guardyotel`.
  - Реализовать middleware для telemetry поверх уже существующих `ValidatorMiddleware` и `Observer`.
  - Fast Path:
    - счётчики
    - latency metrics
    - количество block/redact/retry событий
  - Slow Path:
    - trace spans
    - validator name
    - outcome
    - latency
  - Захват сырых payload'ов сделать только явно включаемой опцией, а не поведением по умолчанию.
  - В конфиге telemetry должен быть явный флаг наподобие `IncludePayloads bool`, по умолчанию `false`.

### 3.4. Multi-turn adapters без нарушения BYOT

- **Контекст:** текущая архитектура guardy намеренно не вводит доменные типы вроде `Message`.
- **Действие:**
  - Не добавлять жёстко зашитый `Message` в ядро.
  - Реализовать generic adapters/helpers в `ext`, а не в core.
  - Обязательный публичный контракт: `MapSlice`.
  - Базовая сигнатура:
    - принимает `extract func(T) string`
    - принимает `inject func(T, string) T`
    - принимает `guardy.Validator[string]`
    - возвращает `guardy.Validator[[]T]`
  - Дополнительные хелперы вроде `MapField` допустимы только если они реально упрощают API, а не дублируют `Map`/`MapSlice`.
  - Добавить пример адаптации `[]ChatMessage` из пользовательского домена.
  - Зафиксировать контракт: если один элемент массива даёт `Block` или `Retry`, по умолчанию блокируется вся коллекция.
  - При `ActionRedact` изменяться должны только те элементы коллекции, по которым реально произошла мутация.

### 3.5. Контракт для Fast ML / local classifiers

- **Цель:** спроектировать fast-path контракт без тяжёлых зависимостей в core.
- **Действие:**
  - Реализовать это в `ext`, не в core.
  - Создать минимальный интерфейс `TextClassifier` для локальных CPU-bound классификаторов.
  - Базовый контракт:
    - `Classify(text string) (ClassifierResult, error)`
    - без `context.Context`, так как это fast-path sync API
  - Ввести `ClassifierResult` с полями:
    - `IsViolation`
    - `Score`
    - `Label`
  - Добавить `MLValidator` как адаптер `TextClassifier -> guardy.Validator[string]`.
  - В scope v2 входит только контракт, adapter и mock/dummy implementation для тестов.
  - Реальные ONNX/FAISS-интеграции оставлять в отдельных пакетах/модулях.
  - Отдельно зафиксировать целевой SLO: < 5 мс только для локального in-process сценария, а не как универсальную гарантию для всех провайдеров.

---

## 4. Сквозные требования для всех фаз

- Любой breaking API change обязан сопровождаться миграцией:
  - README
  - `example_test.go`
  - `examples/*`
  - package docs
- Нужен отдельный migration section или документ `v2 migration guide`.
- Root module `github.com/skosovsky/guardy` должен сохранить минимальный dependency surface.
- Новые экспериментальные или тяжёлые интеграции выносить в подпакеты/подмодули.
- Все новые публичные типы и функции должны иметь godoc-комментарии на английском.
- Новые контракты `ext` должны следовать принципу Minimal API Surface: минимум методов, минимум обязательного стейта, отсутствие привязки к конкретным backend-реализациям.

---

## 5. Definition of Done

1. `go test ./...` проходит на корневом модуле и на подмодулях.
2. `go test -race ./...` проходит, включая сценарии с конкурентным использованием pipeline.
3. `go test -bench . ./...` показывает существенное ускорение `Wordlist` redact path относительно текущего baseline; целевой ориентир для hotfix — не менее `10x` на redaction benchmark.
4. В hot path больше нет runtime-компиляции regex в `Wordlist`.
5. `Pipeline.Use(...)` больше не мутирует исходный экземпляр и безопасен как builder API.
6. В `mapper.go` больше нет ручной пересборки `Report` только ради очистки state-полей.
7. Кодовая база не содержит `StreamOption`; используется `GuardWriterOption`.
8. Обновлены все публичные примеры, README и `example_test.go` под v2 API.
9. Для streaming добавлены примеры:
  - JSON streaming
  - reversible redaction via TokenVault
  - OTel integration
  - generic multi-turn adaptation
10. Для OTel и потенциальных ML adapters тяжёлые зависимости не добавлены в корневой `go.mod`.
11. `Report` содержит и корректно прокидывает `Code` и `Severity` для built-in validators.
12. `PIIValidator` полностью заменяет старый публичный нейминг `PIIMasking` в коде, тестах, README и examples.
13. `MapSlice` покрыт unit-тестами на `Pass`, `Redact`, `Block`, `Retry`.
14. Для `MLValidator` есть unit-тесты с dummy classifier без внешних runtime-зависимостей.

---

## 6. Новые вопросы перед реализацией

1. `Severity` оставляем как свободную строку в `Report`, или вводим строгий тип `type Severity string` с константами `low|medium|high|critical`?
2. Переименование делаем точечное только для `PIIValidator`, или доводим v2 naming до конца и унифицируем все built-in типы/конструкторы в стиле `RegexValidator`, `LengthValidator`, `WordlistValidator`, `NewRegexValidator`?
3. Какой формат reversible token считаем каноническим для `TokenVault`: человекочитаемый (`<PII_12345>`), namespaced (`<GUARDY:PII:12345>`), или opaque/randomized?
~~~~~~
