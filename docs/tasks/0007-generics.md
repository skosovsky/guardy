---
id: 0007
title: "Перевести валидаторы на обобщённые типы"
status: blocked
priority: low
created: 2026-03-16
---

## Зачем

Чтобы проверка сохраняла тип данных приложения.

## Что сделать

Перевести валидаторы на обобщённые типы. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task7.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Техническое задание: Библиотека guardy (Enterprise LLM Guardrails)

## 1. Философия и Цели (Goals)

`guardy` — это легковесная, идиоматичная Go-библиотека для защиты (guardrails) входящих и исходящих данных LLM.
Библиотека строится на принципах **Bring Your Own Types (BYOT)** и **Zero Overhead**. Она не навязывает доменные модели (никаких внутренних `Message` или `Thread`), работая со строками, доменными структурами пользователя и потоками байт (`io.Writer`).

Ключевые архитектурные концепции:

1. **Каскадная валидация (Cascade):** Дешевые O(1) проверки (регулярки) отсекают мусор до запуска дорогих проверок (LLM-as-a-Judge).
2. **Потоковая безопасность (Streaming Guardrails):** Инспекция потока генерации «на лету» с учетом границ UTF-8 символов и слов.
3. **Structured Output Resilience:** Интеграция с оркестраторами для запуска циклов самокоррекции LLM (Validation Loop) через `ActionRetry` и `Feedback`.
4. **Изоляция зависимостей:** Ядро библиотеки содержит только стандартную библиотеку Go и `golang.org/x/sync`. Тяжелые парсеры (JSON Schema и т.п.) живут в отдельных модулях.

---

## 2. Архитектура Ядра (Core Contracts)

### 2.1. Базовые типы (Generic API)

Ядро guardy полностью обобщено (generics). Единственный допустимый контракт валидатора — generic `Validator[T any]`.

```go
package guardy

import "context"

type Action int

const (
    ActionPass   Action = iota // Validation passed
    ActionBlock               // Content should be blocked
    ActionRedact              // Content was redacted (see MutatedText)
    ActionRetry               // Orchestrator should retry with Feedback (LLM correction)
)

type Report struct {
    Action      Action
    Validator   string  // Name of the validator (e.g. "pii_masking")
    Reason      string  // Human-readable reason
    Feedback    string  // Message for LLM retry (when Action == ActionRetry)
    Score       float64 // Optional confidence or distance
    ShadowMode  bool    // If true, block was logged but did not stop the pipeline
    MutatedText string  // Text after redaction (when Action == ActionRedact)
}

// Validator — единственный контракт; возвращает (возможно мутированный) input и Report
type Validator[T any] interface {
    Validate(ctx context.Context, input T) (T, *Report, error)
}
```

### 2.2. BYOT и Контекст

BYOT реализуется за счёт `Validator[T]` и `Pipeline[T]`: пользователь может типизировать пайплайн своим типом `*AgentState`, `*Request` и т.д. Контекст служит только для request-scoped данных (deadline, tracing), без `any` в сигнатурах. Если кастомному RAG-судье нужны факты или прайс-листы, оркестратор инжектит их в `ctx`; реализация `Validator[T]` извлекает их через `ctx.Value` внутри своего кода.

---

## 3. Пайплайны и Каскадная Валидация (Pipeline)

### 3.1. Структура Pipeline

```go
type Pipeline[T any] struct {
    fastPath    []Validator[T]
    slowPath    []Validator[T]
    middlewares []ValidatorMiddleware[T]
    observer    Observer
}

type ValidatorMiddleware[T any] func(next Validator[T]) Validator[T]

type Observer func(ctx context.Context, rep *Report)
```

Конструкция через опции: `NewPipeline[T](WithFastPath(...), WithSlowPath(...), WithObserver(...))`.

### 3.2. Fast Path (последовательный)

- Выполняется последовательно.
- Предназначен для дешевых проверок (длина, стоп-слова, регулярки, PII masking).
- **Short-circuit:** при `ActionBlock` или `ActionRetry` (и `!ShadowMode`) пайплайн немедленно возвращает `RunResult{Output, Reports}` без вызова остальных валидаторов.
- При `ActionRedact` текущий `input` обновляется на результат валидатора и передаётся следующему.
- При `ShadowMode` и `ActionBlock` вызывается `observer(ctx, rep)` и выполнение продолжается как при Pass.

### 3.3. Slow Path (параллельный, read-only)

- Выполняется конкурентно через `errgroup` с `context.WithCancel`.
- Предназначен для дорогих проверок (LLM-as-a-Judge, семантика).
- **Ограничение по контракту:** валидаторы slow-path считаются **read-only** по отношению к `input`. Они **не имеют права** возвращать `ActionRedact`. При неожиданном `ActionRedact` пайплайн возвращает `ErrValidatorFailed`.
- Если `T` — указатель, все горутины получают один и тот же указатель; мутации приведут к data race. Slow-path предназначен только для Pass/Block/Retry (чтение и вердикт, без мутаций).
- **Приоритет итогового Report:** `Block > Retry > (ошибки инфраструктуры) > Pass`. Порядок Reports в slow path недетерминирован; `Decision()` выполняет один проход и выбирает по приоритету.
- При обнаружении **Block** (non-shadow) контекст фазы отменяется (`cancelPhase2()`). При **Retry** контекст не отменяют — ждут завершения всех валидаторов, затем `Decision()` выбирает Block при наличии, иначе Retry.
- При ошибке валидатора в slow path возвращается **частичный RunResult** с уже собранными Reports (fast-path + slow-path), чтобы не терять telemetry.

### 3.4. Shadow Mode (теневой режим)

Контракт: **ShadowMode применим только к ActionBlock**. При `ActionBlock` и `ShadowMode` пайплайн вызывает `observer(ctx, rep)` и продолжает как Pass. Для `ActionRetry` флаг ShadowMode игнорируется. Это позволяет безопасно A/B-тестировать новых судей в продакшене.

---

## 4. Потоковая Валидация (Streaming Guardrails)

### 4.1. GuardWriter

```go
func NewGuardWriter(w io.Writer, p *Pipeline[string], opts ...StreamOption) *GuardWriter
```

`GuardWriter` работает строго с `*Pipeline[string]`. Буферизация чанков использует индексную схему (без O(N²) copy) и корректную UTF-8-границу (`utf8.Valid` / safe-tail). Overlap (streamOverlapSize) предотвращает bypass паттернов на стыке чанков.

### 4.2. Контракт validateAndWrite

```go
result, err := p.Run(ctx, string(chunk))
rep := result.Decision()
// При ActionBlock -> return ErrBlocked
// При ActionRetry -> return ErrRetryRequested (прервать поток, оркестратор retry)
// При ActionRedact -> пишем result.Output в io.Writer (а не chunk!)
// При Pass -> пишем оригинальный chunk
```

**Критично:** при `ActionRedact` в подлежащий writer пишется `result.Output` (мутированный), а не исходный `chunk`. При `ActionRetry` стрим прерывается и возвращается `ErrRetryRequested` — оркестратор не должен отдавать невалидный контент. При `ActionBlock` метод `Write` возвращает `ErrBlocked`.

---

## 5. Интеграция с Validation Loop (Оркестрация)

При нарушении схемы или бизнес-правил валидатор возвращает:

```go
return input, &guardy.Report{
    Action:   guardy.ActionRetry,
    Validator: "jsonschema",
    Reason:   "schema validation failed",
    Feedback: "The 'patient_age' field is missing. Please provide valid JSON.",
}, nil
```

Оркестратор, получив `ActionRetry`, добавляет `Feedback` в контекст сообщений и делает повторный вызов LLM.

---

## 6. Мидлвари Валидаторов (Telemetry & Observability)

```go
type ValidatorMiddleware[T any] func(next Validator[T]) Validator[T]

func (p *Pipeline[T]) Use(mw ...ValidatorMiddleware[T])
```

Мидлвари оборачивают валидаторы в порядке добавления: первый добавленный — внешний (first added = outer). Оборачивание выполняется при вызове `Use()` (compile-time): цепочки кэшируются в `fastPathWrapped`/`slowPathWrapped`, чтобы при `Run` не было аллокаций в hot path.

---

## 7. Паттерн Lens / Map-адаптер

Стандартные валидаторы (`ext.Regex`, `ext.PIIMasking` и т.д.) реализуют `Validator[string]`. Для интеграции в `Pipeline[*AgentState]` используется адаптер `Map`:

```go
func Map[T any, U any](v Validator[U], extract func(T) U, inject func(T, U) T) Validator[T]
```

При `rep != nil && rep.Action == ActionRedact` обязательно вызывается `input = m.inject(input, newSub)` перед возвратом. **MutatedText** в Report при Redact очищается на уровне T (он описывает U, не T); мутация применяется через inject.

**Пример сборки:**
```go
piiGuard := ext.NewPIIMasking()
pipeline := guardy.NewPipeline(guardy.WithFastPath(
    guardy.Map(piiGuard,
        func(s *AgentState) string { return s.LastGeneration },
        func(s *AgentState, redacted string) *AgentState { s.LastGeneration = redacted; return s },
    ),
))
result, err := pipeline.Run(ctx, currentState)
// result.Output, result.Reports, result.Decision()
```

**Тест-кейсы:** в Lens Mutation Test должны быть явно покрыты оба варианта:
- `T` — value-тип (структура по значению),
- `T` — pointer-тип (`*DummyState`),
чтобы убедиться, что `inject` корректно работает с value и pointer-семантикой (в т.ч. при переприсвоении указателей).

---

## 8. Изоляция Модулей (Ext Ecosystem)

- **В корневом go.mod:** `ext/regex`, `ext/length`, `ext/wordlist`, `ext/pii_masking`, `ext/tag_sanitizer`, `semantic_validator`, `llm_judge`. Все реализуют `Validator[string]` (кроме semantic/llm, которые могут быть generic).
- **Отдельный модуль:** `ext/jsonschema/` (путь импорта `github.com/skosovsky/guardy/ext/jsonschema`) с собственным `go.mod`. `NewJSONSchemaValidator(schema string)` создаёт `Validator[string]`. При валидном JSON — `ActionPass`. При нарушении схемы — `ActionRetry` с заполненным `Feedback`. Корневой `go.mod` guardy не содержит зависимостей jsonschema.

---

## 9. Критерии Приемки (Definition of Done)

1. **Generic Core:** Ядро использует `Validator[T any]` и `Pipeline[T any]`; метод `Validate` возвращает `(T, *Report, error)`.
2. **Изоляция go.mod:** Корневой `go.mod` — только stdlib и `golang.org/x/sync`. JSON Schema и тяжёлые парсеры — в `ext/jsonschema/`.
3. **Validation Loop:** `Report` содержит `Feedback`; константа `ActionRetry`; short-circuit на Block и Retry в пайплайне.
4. **Middleware:** `ValidatorMiddleware[T]` и `Use(mw...)`; валидаторы оборачиваются при вызове `Use()` (compile-time), цепочки кэшируются.
5. **Streaming Safety:** `GuardWriter` пишет `newText` при ActionRedact; корректно обрабатывает UTF-8 и границы слов; `go test -race` проходит.
6. **Lens Mutation:** `guardy.Map` с `extract`/`inject`; тесты на value и pointer типы.
7. **No Context Stuffing in Core:** Ядро не содержит доменных ключей; передача RAG/Clinic Data — через `ctx.Value` в кастомных `Validator[T]`.
~~~~~~
