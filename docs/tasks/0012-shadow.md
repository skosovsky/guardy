---
id: 0012
title: "Уточнить управление потоком и теневые политики"
status: blocked
priority: low
created: 2026-06-03
---

## Зачем

Чтобы наблюдение за политикой не меняло выдачу без явного решения.

## Что сделать

Уточнить управление потоком и теневые политики. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task12.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
Вот Техническое Задание на реализацию двух критических архитектурных замыканий в библиотеке `guardy`. Эти изменения устраняют последние нестыковки в контрактах (Category A) и завершают формирование `guardy` как предсказуемого Policy Engine.

---

# Техническое Задание: Завершение архитектуры пайплайнов (Stream Control & Policy Shadowing)

## 1. Цели и рамки

**Цель:** Обеспечить 100% покрытие принципа "Zero String Parsing" для потоковых (streaming) сценариев и гарантировать консистентное поведение теневого режима (Shadow Mode) на всех этапах выполнения пайплайна.
**Границы:** Ядро (`stream.go`, `pipeline.go`, `errors.go`, `bind.go`, `codes.go`), аудит `ext/*` (тесты Code/Retryable), документация. `PostBindValidator` в scope. `Map` для `json.RawMessage` и расширение `jsonredact` — вне scope.

---

## 2. Задача 1: Структурированные ошибки для потоков (StreamError)

> **Реализовано:** `GuardWriter` возвращает `*StreamError` с **value snapshot** `Report` (поле `Report Report`, не `*Report`); `rep.Clone()` при сборке ошибки. `errors.Is(err, ErrBlocked)` и `errors.As(err, &se)` работают. Ниже — исходное ТЗ; сигнатуры в примерах могут отличаться от кода.

### Контекст проблемы

В данный момент `GuardWriter` (модуль `stream.go`) при срабатывании защиты возвращает "голые" ошибки (`ErrBlocked`, `ErrRetryRequested`). Потребитель теряет доступ к объекту `Report` (с его `Code`, `Retryable`, `SafeUserMessage`), который генерируется пайплайном, что нарушает консистентность API по сравнению с синхронными вызовами и interceptors.

### Требования к реализации

1. **Новый тип ошибки:** В `errors.go` (или `stream.go`) добавить строго типизированную ошибку, инкапсулирующую решение пайплайна.
```go
type StreamError struct {
    Action Action
    Report *Report
    Err    error // Базовая ошибка (ErrBlocked или ErrRetryRequested) для Unwrap
}

func (e *StreamError) Error() string {
    return fmt.Sprintf("stream validation failed: %s", e.Err.Error())
}

func (e *StreamError) Unwrap() error {
    return e.Err
}

```


2. **Обновление `GuardWriter`:** В методе `Write` (или внутреннем `fail`), где сейчас возвращается `ErrBlocked`, необходимо собирать `StreamError`.
*Для заполнения `Report` потребуется сохранять `Decision()` из результатов выполнения чанка.*
```go
// Пример целевого поведения в stream.go:
case ActionBlock:
    return 0, &StreamError{
        Action: ActionBlock,
        Report: currentReport,
        Err:    ErrBlocked,
    }

```


3. **Обратная совместимость (Clear Break):** Благодаря методу `Unwrap()`, старые проверки `errors.Is(err, guardy.ErrBlocked)` продолжат работать, но теперь потребитель сможет сделать `errors.As(err, &streamErr)` и получить машиночитаемый `Code` и `SafeUserMessage`.

---

## 3. Задача 2: Поддержка Shadow Mode для контекстных политик

### Контекст проблемы

Фаза `PolicyValidators` в `pipeline.go` в данный момент реализует жесткий short-circuit. Если правило возвращает `ActionBlock` + `ShadowMode: true`, пайплайн останавливает выполнение, игнорируя суть теневого режима (канарское тестирование политик без влияния на поток).

### Требования к реализации

1. **Обновление цикла Policy:** В `pipeline.go` (приблизительно строки 185–205) необходимо скопировать паттерн обработки `ShadowMode`, который уже реализован для фазы `FastPath`.
```go
// Логика внутри цикла обхода policy-валидаторов:
if rep != nil && rep.Action == ActionBlock && rep.ShadowMode {
    // Если есть подписчик телеметрии - уведомляем его
    if p.observer != nil {
        p.observer(ctx, rep)
    }
    // Сохраняем стейт и продолжаем пайплайн, НЕ прерывая поток
    current = out
    continue
}

// Существующая жесткая остановка для НЕ-shadow блокировок:
if rep != nil && (rep.Action == ActionBlock || rep.Action == ActionRetry) && !rep.ShadowMode {
    return RunResult[T]{Output: out, Reports: reports}, nil
}

```


2. **Гарантия изоляции:** Изменения не должны затрагивать логику передачи `Attributes` (контекста политик). Они влияют только на маршрутизацию при возврате `Report`.

---

## 4. Критерии приемки (Definition of Done)

1. **Stream Control Flow:** При потоковой записи, если валидатор возвращает блокировку, вызывающая сторона делает `errors.As(err, &se)` в `*StreamError` и читает `se.Report.Code` / `se.Report.SafeUserMessage` (snapshot `Report`, не указатель).
2. **Policy Shadowing:** Написан unit-тест в `pipeline_test.go`, доказывающий, что кастомный `PolicyValidator`, возвращающий `ActionBlock` с `ShadowMode: true`, вызывает `p.observer`, но пропускает `input` дальше по пайплайну до финального выхода.
3. **Стабильность:** `make test` и `make lint` проходят успешно без регрессий в существующих модулях (особенно в `ext/*`).

---

*Примечание: StreamError и policy shadow закрыты в этом ТЗ. Маппинг `json.RawMessage` — отдельно в task13 (`MapJSONRawMessage`).*

---

## Исторический контекст (расширения task12)

Ниже — заметки этапа проектирования; **канонический контракт — код и таблица «Состояние реализации»**.

| Тема                         | Статус                        | Где смотреть                                                                                             |
| ---------------------------- | ----------------------------- | -------------------------------------------------------------------------------------------------------- |
| **PostBindValidator**        | Реализовано                   | [`bind.go`](../bind.go): интерфейс на `*T` после `json.Unmarshal`; `CodePostBindViolation`, `RetryError` |
| **ext/* + Code / Retryable** | Реализовано                   | `ext.WithCode` в production; schema → `CodeJSONSchemaInvalid`                                            |
| **Policy builders**          | Реализовано (task11)          | [`policy.go`](../policy.go): `NewAttributeEquals`, `NewAttributePresent`                                 |
| **jsonredact**               | Модуль task11, вне DoD task12 | [`ext/jsonredact`](../ext/jsonredact); ADR [task11-redaction.md](task11-redaction.md)                    |
| **MapJSONRawMessage**        | Реализовано (task13)          | [`mapper.go`](../mapper.go)                                                                              |

---

## Состояние реализации (task12)

| Область              | Статус          | Примечание                                                      |
| -------------------- | --------------- | --------------------------------------------------------------- |
| StreamError          | Готово          | `*StreamError`, `rep.Clone()` в snapshot; `errors.As(err, &se)` |
| Policy shadow        | Готово          | Ветка как fast-path; `observer(policyCtx, rep)`                 |
| PostBindValidator    | Готово          | `CodePostBindViolation`; pointer receiver в godoc               |
| ext/* Code+Retryable | Готово          | Аудит + тесты length/regex/jsonschema                           |
| Policy builders      | Готово (task11) | `NewAttributeEquals`, `NewAttributePresent`                     |
| jsonredact           | Вне DoD task12  | Модуль из task11; не расширяем в этом PR                        |
| Map json.RawMessage  | Готово (task13) | `MapJSONRawMessage` в `mapper.go`                               |

Канонические коды: `CodeJSONInvalid`, `CodeJSONRedactCorrupted`, `CodeJSONSchemaInvalid` (не устаревший пример `SCHEMA_VIOLATION` из аудита).
~~~~~~
