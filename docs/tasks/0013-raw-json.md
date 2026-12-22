---
id: 0013
title: "Безопасно преобразовать json.RawMessage"
status: blocked
priority: low
created: 2026-06-03
---

## Зачем

Чтобы изменения JSON сохраняли данные вне выбранного поля.

## Что сделать

Безопасно преобразовать json.RawMessage. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task13.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Техническое Задание (Task 13): Безопасный маппинг для `json.RawMessage`

## 1. Контекст и проблематика

В современных сценариях использования LLM (особенно в Tool Calling и Structured Outputs) аргументы вызовов часто передаются как нетипизированные фрагменты JSON (`json.RawMessage` / `[]byte`).
Текущий функционал `guardy` требует от хост-приложения писать ручной и небезопасный boilerplate для применения текстовых валидаторов (PII, Regex) к таким полям. Слепой каст `string(raw)` с последующим маскированием (`Redact`) может нарушить синтаксическую целостность JSON, что приведет к скрытым падениям на этапе десериализации.

## 2. Цели

Реализовать первоклассную поддержку валидации и маскирования полей типа `json.RawMessage` внутри обобщенного пайплайна (структур), обеспечив строгую гарантию валидности итогового JSON и бесшовную интеграцию с контрактами `guardy.Report`.

## 3. Требования к API (`mapper.go`)

Необходимо добавить новую функцию `MapJSONRawMessage` (или `MapJSONRaw`), которая принимает внутренний текстовый валидатор и функции-аксессоры (getter/setter).

**Целевая сигнатура:**

```go
func MapJSONRawMessage[T any](
    v Validator[string],
    extract func(*T) json.RawMessage,
    inject func(*T, json.RawMessage) *T,
) Validator[T]

```

## 4. Логика работы (Требования к безопасности)

Обертка должна инкапсулировать следующие проверки (строго в указанном порядке):

1. **Bypass пустых значений:** Если `extract` возвращает `nil`, `[]byte("")` или **точный** литерал `json.RawMessage("null")`, валидатор должен немедленно возвращать `input` и успешный `Report` (без вызова внутреннего валидатора). Пробельный вариант вроде `" null "` **не** bypass — inner validator вызывается.
2. **Делегирование:** Приведение `json.RawMessage` к `string` и передача во внутренний `Validator[string]`.
3. **Обработка Block/Retry:** Если внутренний валидатор блокирует запрос (или требует Retry), пробросить его `Report` и `error` наверх без изменений.
4. **Гарантия целостности JSON (Критично):** Если внутренний валидатор возвращает `ActionRedact` (мутирует строку):
* Необходимо проверить мутированную строку через `json.Valid([]byte(mutatedStr))`.
* **При успехе:** Вызвать `inject` с новым значением и вернуть успешный `Report`.
* **При провале (JSON сломан):** Перехватить управление. Запретить инжект сломанного JSON. Сгенерировать новый `Report`:
* `Action: ActionRetry` (сигнал для LLM пересобрать аргументы)
* `Code: CodeJSONRedactCorrupted` (`JSON_REDACT_CORRUPTED` в `codes.go`; отдельно от `CodeJSONInvalid` для parse/bind)
* `Retryable: true`, `Feedback` / `Reason`: *"redaction corrupted JSON structure"*
* В **пайплайне** возвращать `(input, *Report, nil)` — не `RetryError` (контракт `Validator[T]`; иначе `ErrValidatorFailed`). `RetryError` — для `ValidateAndDecode`, interceptors (`WrapInput`/`WrapOutput`), и transport adapters.





## 5. Критерии приемки (Definition of Done)

1. **Type-Safe Redaction:** `MapJSONRawMessage` не паникует и не пропускает невалидный JSON после redact — возвращает `ActionRetry` + `CodeJSONRedactCorrupted`. Покрытие в тестах: [`TestMapJSONRawMessage_Redact_ValidJSON_PII`](../mapper_json_raw_ext_test.go) (ext PII, валидный JSON после redact) и [`TestMapJSONRawMessage_Redact_BreaksJSON_Regex`](../mapper_json_raw_ext_test.go) (ext regex ломает синтаксис, напр. удаление `"`). Буквальный сценарий «PII удалил кавычку» не обязателен: дефолтная замена PII обычно сохраняет `json.Valid`.
2. **Zero String Parsing:** Ошибка о сломанном JSON содержит машиночитаемый `Code` и флаг `Retryable`, чтобы оркестратор агентов мог обработать это без парсинга текста ошибки.
3. **Тестирование Edge-кейсов:** Покрыты сценарии с `nil`, пустой строкой и литералом `"null"`.
4. **Документация (DX):** В `README.md` (или `examples/`) добавлен пример использования `MapJSONRawMessage` для DTO агента, принимающего `ToolArgs json.RawMessage`.

## 6. Вне рамок задачи (Out of Scope)

* Рекурсивный обход AST внутри `json.RawMessage` (если нужно маскировать только конкретные ключи, хост должен использовать модуль `ext/jsonredact` или десериализовать поле в структуру).
* Валидация произвольных бинарных данных (картинки/протобафы), отличных от JSON.

---

## Состояние реализации

| Область             | Статус | Примечание                                                                                                                                                                                                                                              |
| ------------------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `MapJSONRawMessage` | Готово | [`mapper.go`](../mapper.go), bypass empty/exact `null`, `CodeJSONRedactCorrupted` при битом Redact                                                                                                                                                      |
| Тесты               | Готово | [`mapper_json_raw_test.go`](../mapper_json_raw_test.go), [`mapper_json_raw_ext_test.go`](../mapper_json_raw_ext_test.go) (PII/regex), [`pipeline_test.go`](../pipeline_test.go) `TestPipeline_MapJSONRawMessage_RedactUpdatesOutput`, whitespace `null` |
| Пример              | Готово | [`examples/agent_tool_args`](../../examples/agent_tool_args)                                                                                                                                                                                            |
| Документация        | Готово | README, `task11-redaction.md`                                                                                                                                                                                                                           |
~~~~~~
