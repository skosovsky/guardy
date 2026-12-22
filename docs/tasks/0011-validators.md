---
id: 0011
title: "Обновить контракты валидаторов и редактирование данных"
status: blocked
priority: low
created: 2026-06-03
---

## Зачем

Чтобы преобразование отдельных полей сохраняло тип структуры.

## Что сделать

Обновить контракты валидаторов и редактирование данных. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task11.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Техническое Задание: Архитектурное обновление библиотеки валидации и safety-контроля (Clear Break)

> **Historical spec.** Current API contracts (ExecutionScope, disposition routing, `ValidateAndDecode`) are defined in [task14.md](task14.md).

## 1. Концепция и принципы

Данное техническое задание описывает мажорное обновление архитектуры библиотеки валидации. Библиотека эволюционирует из простого потокового фильтра текста (text-in/text-out) в **универсальный Policy & Safety Engine**, способный обслуживать сложные графы исполнения, работу со структурированными данными и контекстными политиками.

**Ключевые принципы релиза:**

1. **Clear Break (чистый разрыв):** Отказ от обратной совместимости ради построения семантически корректных контрактов.
2. **Строгая изоляция (Zero Domain Knowledge):** Библиотека не содержит бизнес-терминов хост-приложений. Все интеграции строятся через обобщенные типы (Generics) и контракты метаданных.
3. **Отказ от String Parsing:** Все решения, которые принимает библиотека, должны возвращаться в виде строго типизированных сигналов для вызывающей стороны, исключая необходимость парсить тексты ошибок.

---

## 2. Архитектурные изменения

### 2.1. Структурированный артефакт принятия решений (Structured Report)

**Проблема:** Возврат текстовых причин (`Reason`) вынуждает вызывающую сторону парсить строки для определения дальнейших действий (например, можно ли повторить запрос или нужно прервать процесс).
**Решение:** Превратить `Report` в полноценный DTO для управления потоком (Control Flow).

**Изменения в контракте `Report`:**
Добавить типизированные флаги и поля:

* `Code string` — строгий машиночитаемый идентификатор сработавшего правила (Enum/Constant).
* `Retryable bool` — флаг, указывающий, имеет ли смысл повторная попытка (например, LLM может исправить ошибку JSON-схемы, но не может обойти запрет прав доступа).
* `Escalate bool` (или `Fatal bool`) — флаг жесткой остановки всего вышестоящего пайплайна (означает, что инцидент не подлежит локальному восстановлению).
* `SafeUserMessage string` — опциональное сообщение, очищенное от внутренних деталей, которое безопасно транслировать конечному пользователю.

### 2.2. Контракт контекстных политик (Context-Aware Policy Validators)

**Проблема:** Валидаторы имеют доступ только к полезной нагрузке (`input T`), из-за чего проверка прав или политик (например, "доступ к внешним ресурсам") перетекает в слой бизнес-логики хост-приложения.
**Решение:** Внедрить стандартизированный механизм передачи safety-контекста.

**Изменения:**

* Расширить сигнатуру или предоставить специализированные `PolicyValidator[T]`, которые помимо `input` принимают `Attributes` (например, `map[string]any` или типизированный `Metadata` контракт).
* Это позволит регистрировать декларативные правила внутри пайплайна библиотеки: *"Если `Attributes["role"] != "admin"`, применить `ActionBlock`"*.
* В результате бизнес-логика вызывающей стороны полностью освобождается от ветвлений безопасности.

### 2.3. Поддержка мутаций (Redact) для структурированных данных

**Проблема:** Действие `ActionRedact` хорошо работает со строками, но ломает флоу при работе со структурированными форматами, превращаясь в жесткую блокировку (`Block`).
**Решение:** Сделать мутации безопасными для типов (Type-Safe Mutations).

**Изменения:**

* Контракт `Validator[T any]` должен гарантировать, что при возврате `ActionRedact` возвращается валидный измененный объект типа `T`, а не абстрактная строка.
* **Реализация (не монолитный JSON-walker в ядре):**
  * Рекурсивная мутация строк внутри JSON — модуль [`ext/jsonredact`](../ext/jsonredact/jsonredact.go) (parse → walk → marshal).
  * Одно поле `json.RawMessage` на struct DTO — [`MapJSONRawMessage`](../mapper.go) + `Validator[string]` (PII, regex).
  * Отдельные поля нативного struct — [`Map`](../mapper.go) (lens `extract` / `inject`).
* Вызывающая сторона получает валидный (хоть и мутированный) JSON и может продолжать работу без падений на этапе десериализации.

### 2.4. Единый контракт "Validate & Bind" (Trusted Artifact)

**Проблема:** Вызывающая сторона проводит двойную работу — сначала запускает библиотечную проверку схемы, а затем делает десериализацию и повторную валидацию типов на своей стороне.
**Решение:** Внедрить единый шаг валидации и привязки данных.

**Изменения:**

* Реализовать обобщенные функции вида:
`func ValidateAndDecode[T any](ctx context.Context, scope ExecutionScope, p *Pipeline[string], raw string) (*T, *Report, error)`
* Этот метод внутри библиотеки должен инкапсулировать:
1. Проверку "сырого" формата (сигнатуры, длина, инъекции).
2. Выполнение структурной валидации (JSON Schema).
3. Безопасную десериализацию в целевой тип `T`.


* Вызывающая сторона получает доверенный, строго типизированный артефакт (`*T`) вместе со статусом (`Report`), что исключает дублирование проверок и "слепые зоны" между слоем защиты и слоем исполнения.

---

## 3. Критерии приемки (Definition of Done)

1. **Zero String Parsing:** Ни один возвращаемый статус или код причины не требует использования `strings.Contains` или регулярных выражений на стороне потребителя для управления логикой (повтор/отмена).
2. **Type-Safe Redaction:** При срабатывании `ActionRedact` на структурированных данных (JSON/Struct) пайплайн успешно возвращает мутированный объект того же типа, сохраняя его синтаксическую корректность.
3. **Domain Agnostic:** В кодовой базе отсутствуют любые признаки конкретных предметных областей. Все конфигурации авторизации и политик осуществляются исключительно через универсальные инъекции атрибутов (`Attributes` / `Context`).
4. **Single Pass Handshake:** Предоставлены API-контракты (`ValidateAndDecode`, ранее `ValidateAndBind`), позволяющие потребителю за один вызов получить и результат прохождения политик безопасности, и готовый к использованию типизированный объект.

---

## Состояние реализации

| Область             | Статус     | Примечание                                                                                                                                                          |
| ------------------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Structured Report   | Готово     | `Retryable`, `Fatal` (alias Escalate), `SafeUserMessage`; `IsTerminalDeny()`, `IsRetryableCorrection()`, `PublicMessage()`, `OrchestratorMessage()`, `FinishReport` |
| HTTP / interceptors | Готово     | `PublicMessage()` без утечки `Feedback`; retry hint через `OrchestratorMessage` / `RetryError`                                                                      |
| Policy validators   | Готово     | `WithPolicyValidators`; `NewAttributeEquals` / `NewAttributePresent`; missing key → `CodeAttributeMissing` (task14: `ExecutionScope`)                               |
| Pipeline output     | Готово     | `out` валидатора на Pass и Redact попадает в `RunResult.Output`                                                                                                     |
| JSON redact         | Готово     | `ext/jsonredact` + `MapJSONRawMessage`; ADR [task11-redaction.md](task11-redaction.md)                                                                              |
| ValidateAndBind     | Superseded | **Removed in task14.** Use `ValidateAndDecode(ctx, scope, pipeline, raw)`; bind JSON errors с `CodeJSONInvalid`                                                     |
| ValidateAndDecode   | Готово     | Raw-first pipeline + `json.Unmarshal` + optional `PostBindValidator`; disposition via `IsTerminalDeny()` / `IsRetryableCorrection()`                                |
| Документация        | Готово     | README migration; примеры на `Code` / `PublicMessage`                                                                                                               |

**Backlog:** нет (task13 закрыл `MapJSONRawMessage` для `json.RawMessage`).

# Task11: Type-safe redaction patterns

## Native structs — `guardy.Map`

Use `guardy.Map` with `extract` / `inject` lenses to run `Validator[string]` (PII, regex, wordlist) on a field while keeping type `T`:

```go
v := guardy.Map(
  piiV,
  func(m *AgentState) string { return m.Content },
  func(m *AgentState, s string) *AgentState { m.Content = s; return m },
)
```

`Map` signature is `inject func(T, U) T` ([`mapper.go`](../mapper.go)). When `T` is `*AgentState`, `inject` returns `*AgentState` (as below). For value-type structs (`T` is `MyDTO`), `inject` must return `MyDTO` by value — see [`ext/mapper_test.go`](../ext/mapper_test.go) `TestMap_LensMutation_ValueType`.

On `ActionRedact`, `inject` receives the mutated sub-value; `Report.MutatedText` is cleared at the `T` level (see `mapper.go`).

## `json.RawMessage` on structs — `MapJSONRawMessage`

For a single opaque JSON field on a struct (tool args, partial structured output), use `guardy.MapJSONRawMessage` with `ext` string validators (PII, regex). `extract` / `inject` must be non-nil. Redaction is applied only when the mutated text stays `json.Valid`; otherwise `ActionRetry` with `CodeJSONRedactCorrupted` (not `CodeJSONInvalid`). Whitespace-padded `null` (e.g. `" null "`) is **not** bypassed — only `nil`, empty, and exact `null`.

## JSON payloads — `ext/jsonredact`

For recursive redaction inside JSON text, use `jsonredact.NewJSONRedactValidator(leaf, name)`:

1. Parse JSON to `any`
2. Apply `leaf` to each string value
3. `json.Marshal` — output stays valid JSON

Compose in `Pipeline[string]` fast-path before `ValidateAndDecode`.

## Pipeline output semantics

After task11 review fixes, **both** `ActionPass` and `ActionRedact` propagate validator `out` into `RunResult.Output` (not only redact).

## Control-flow messages

- **End users / HTTP:** `report.PublicMessage()` (never exposes `Feedback`)
- **LLM / orchestrator:** `report.OrchestratorMessage()` or `RetryError.Feedback`
~~~~~~
