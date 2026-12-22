---
id: 0010
title: "Проверять ввод и вывод через middleware"
status: blocked
priority: low
created: 2026-04-02
---

## Зачем

Чтобы единообразно обрабатывать вход приложения и ответ модели.

## Что сделать

Проверять ввод и вывод через middleware. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task10.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
Вот техническое задание (ТЗ) на адаптацию `guardy` для работы в качестве универсального Middleware (перехватчика), сохраняя архитектурную чистоту и принцип «Clean Break» (без привязки к конкретным библиотекам роутинга).

Мы не будем импортировать внешние библиотеки в ядро `guardy`. Вместо этого мы реализуем паттерн **Generic Decorator / Interceptor** через функции высшего порядка. Любая библиотека (включая `routery`) сможет легко использовать эти декораторы, так как они опираются на стандартную сигнатуру `func(ctx, req) (res, err)`.

---

# ТЗ: Интеграция `guardy` как универсального Middleware (Input/Output Guards)

## Состояние реализации (репозиторий)

Реализовано: `http_guard.go` + `http_guard_test.go`, `interceptor.go` (`WrapInput` / `WrapOutput`), `RetryError` с `Unwrap` → `ErrRetryRequested`, пример `examples/generic_decorator`, тесты в `interceptor_test.go`. Сентинел **`ErrBlocked`** в коде: `guardy: input blocked` (совместимость с `GuardWriter` / stream), а не формулировка из черновика ниже. Дедлайны: только через `context.Context` у вызывающего кода.

## Контекст и Цели
HTTP-слой живёт в `http_guard.go` (`Guard` и др.), жёстко привязан к `net/http` (`func(http.Handler) http.Handler`).
**Цель:** Расширить применимость `guardy`, позволив оборачивать произвольные функции исполнения (например, походы к LLM или вызовы БД) для проверки входных данных (Input Guard) и выходных данных (Output Guard), не загрязняя ядро сторонними зависимостями.

## Архитектурные принципы
1. **Функции высшего порядка (Go Way):** Вместо создания собственных интерфейсов `Middleware`, `guardy` предоставит generic-обертки для функций с сигнатурой `func(context.Context, Req) (Res, error)`.
2. **Clean Break:** Ядро не знает про существование внешних роутеров или LLM-клиентов.
3. **Двусторонняя фильтрация:** Независимая поддержка валидации входа (пре-процессинг) и выхода (пост-процессинг).

---

## План реализации

### Этап 1: Рефакторинг терминологии (Изоляция HTTP)
Исторически `middleware.go` создавал путаницу, так как термин "Middleware" резервируется для generic-оберток.
* **Задача:** Переименовать в `http_guard.go` (или `http.go`) — **сделано:** `http_guard.go`.
* Оставить `func Guard[T any](...)` как специфичный хелпер для `net/http`, но отвязать слово `Middleware` от HTTP-реализации.

### Этап 2: Стандартизация ошибок (Sentinel Errors)
Чтобы внешний код (или роутер) понимал, почему пайплайн прервал выполнение, `guardy` должен возвращать типизированные ошибки.
* **Задача:** В `errors.go` — сентинелы и `RetryError`:
  - `ErrBlocked` в репозитории: `errors.New("guardy: input blocked")` (единый с `GuardWriter`).
  - `RetryError` с полями `Feedback`, `Report`; `Error()` с фолбэками; `Unwrap() error` → `ErrRetryRequested` для `errors.Is`.

### Этап 3: Реализация Generic Декораторов (`decorator.go` или `interceptor.go`)
Создать новый файл `interceptor.go` с двумя функциями высшего порядка, которые оборачивают любую логику исполнения.

**1. Input Guard (Пре-процессинг):**
```go
// WrapInput оборачивает функцию исполнения пайплайном guardy.
// Если пайплайн возвращает ActionRedact, в next() передается мутированный Req.
// Если ActionBlock или ActionRetry, выполнение прерывается и возвращается ошибка.
func WrapInput[Req, Res any](
    pipeline *Pipeline[Req],
    next func(context.Context, Req) (Res, error),
) func(context.Context, Req) (Res, error) {
    return func(ctx context.Context, req Req) (Res, error) {
        // 1. Запускаем guardy для Req
        result, err := pipeline.Run(ctx, req)
        if err != nil {
            var zero Res
            return zero, err // Внутренняя ошибка пайплайна
        }

        rep := result.Decision()
        switch rep.Action {
        case ActionBlock:
            var zero Res
            return zero, fmt.Errorf("%w: %s", ErrBlocked, rep.Reason)
        case ActionRetry:
            var zero Res
            return zero, &RetryError{Feedback: rep.Feedback, Report: *rep}
        }

        // ActionPass или ActionRedact -> вызываем next() с мутированным/исходным входом
        return next(ctx, result.Output)
    }
}
```

**2. Output Guard (Пост-процессинг):**
```go
// WrapOutput выполняет next(), а затем валидирует результат Res пайплайном guardy.
// Мутирует выходной результат при ActionRedact.
func WrapOutput[Req, Res any](
    pipeline *Pipeline[Res],
    next func(context.Context, Req) (Res, error),
) func(context.Context, Req) (Res, error) {
    return func(ctx context.Context, req Req) (Res, error) {
        // 1. Сначала выполняем основную логику
        res, err := next(ctx, req)
        if err != nil {
            return res, err // Пробрасываем ошибку исполнения как есть
        }

        // 2. Валидируем результат
        result, err := pipeline.Run(ctx, res)
        if err != nil {
            var zero Res
            return zero, err
        }

        rep := result.Decision()
        switch rep.Action {
        case ActionBlock:
            var zero Res
            return zero, fmt.Errorf("%w: %s", ErrBlocked, rep.Reason)
        case ActionRetry:
            var zero Res
            return zero, &RetryError{Feedback: rep.Feedback, Report: *rep}
        }

        // ActionPass или ActionRedact -> возвращаем итоговый Output
        return result.Output, nil
    }
}
```

### Этап 4: Примеры интеграции (Examples)
Добавить `examples/generic_decorator/main.go`, показывающий использование:
1. Создание мок-функции `AskLLM(ctx, prompt string) (string, error)`.
2. Создание пайплайна токсичности для входа (`WrapInput`).
3. Создание пайплайна утечки для выхода (`WrapOutput`) — в примере regex как аналог; для PII см. `ext.NewPIIValidator`.
4. Демонстрация того, как эти функции вкладываются друг в друга (подобно луковице), создавая безопасный шлюз, который **идеально ложится на `Executor` любого роутера через `ExecutorFunc`**.

---

## Критерии приемки (DoD)
1. В `go.mod` нет новых сторонних зависимостей.
2. Файл HTTP-слоя — `http_guard.go` (вместо `middleware.go`), фокус на `Guard` для HTTP.
3. Добавлен `interceptor.go` (или `decorator.go`) с функциями `WrapInput` и `WrapOutput`.
4. Реализован и задокументирован типизированный маппинг действий пайплайна в `error` (`ErrBlocked`, `RetryError`), чтобы внешний код мог программно реагировать на блокировки.
5. Написаны тесты, подтверждающие, что `WrapInput` не вызывает `next()` при блокировке, а `WrapOutput` перехватывает результат успешного выполнения `next()`.
~~~~~~
