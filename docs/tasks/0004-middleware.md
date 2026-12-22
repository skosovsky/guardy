---
id: 0004
title: "Добавить middleware для pipeline"
status: blocked
priority: low
created: 2026-03-05
---

## Зачем

Чтобы оборачивать обработку без правки каждого валидатора.

## Что сделать

Добавить middleware для pipeline. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Для подтверждения статуса нужен исходный акт приёмки или сверка с соответствующей версией. Повторно не выполнять.

## Заметки

Архив. Источник — `.cursor/docs/task4.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
ТЗ: Глобальные мидлвары (Pipeline Middleware) для guardy
1. Цель и мотивация
В текущей версии guardy мидлвары работают только на уровне отдельных валидаторов (guardy.Middleware оборачивает Validator). Это не позволяет:

Замерять общее время выполнения всего контура безопасности (всех тиров).

Единообразно логировать и собирать метрики по итоговым результатам (FinalAction, Code, Reason), не "заглядывая" внутрь приложения.

Экспортировать данные о заблокированных запросах (Audit Logging) независимым от бизнес-логики слоем.

Создавать единый OpenTelemetry span для процесса валидации.

Задача: Добавить PipelineMiddleware, который будет оборачивать вызов метода Pipeline.Run целиком. Использование должно оставаться строго опциональным.

2. Новые типы данных (pipeline.go или middleware.go)
Необходимо определить сигнатуру обработчика пайплайна и самого глобального мидлвара.

Go
// PipelineHandler описывает функцию выполнения всего пайплайна валидации.
type PipelineHandler func(ctx context.Context, input Input) (Report, error)

// PipelineMiddleware оборачивает выполнение всего пайплайна для добавления сквозной логики (метрики, аудит).
type PipelineMiddleware func(next PipelineHandler) PipelineHandler
3. Расширение опций и структуры (pipeline.go)
Необходимо добавить механизм внедрения мидлваров при создании пайплайна:

Опция:
Создать функцию-опцию:

Go
func WithPipelineMiddleware(mw ...PipelineMiddleware) PipelineOption
Структура Pipeline:

Добавить поле pipelineMiddlewares []PipelineMiddleware для хранения переданных мидлваров (заполняется через опцию).

Добавить поле handler PipelineHandler для хранения скомпилированной цепочки вызовов.

4. Сборка цепочки в NewPipeline
В конструкторе NewPipeline, после применения всех опций:

Выделить текущую логику метода Run (проход по Tier 1, 2, 3 и формирование Report) во внутреннюю функцию coreHandler := func(ctx context.Context, input Input) (Report, error) { ... }.

Если len(pipelineMiddlewares) == 0, просто присвоить p.handler = coreHandler.

Если мидлвары есть, обернуть coreHandler в цикле в обратном порядке (First In — First Wrapped), аналогично логике в flowy:

Go
handler := coreHandler
for i := len(p.pipelineMiddlewares) - 1; i >= 0; i-- {
    handler = p.pipelineMiddlewares[i](handler)
}
p.handler = handler
5. Обновление метода Run
Метод Run структуры Pipeline должен стать максимально простым фасадом, делегирующим работу скомпилированному хендлеру:

Go
func (p *Pipeline) Run(ctx context.Context, input Input) (Report, error) {
    if p.handler != nil {
        return p.handler(ctx, input)
    }
    // Fallback или panic, если скомпилировано неверно
}
6. Примеры использования (Для документации)
Добавить в README.md (раздел Middlewares) пример создания PipelineMiddleware.

Пример (Метрики/Логирование):

Go
func MetricsMiddleware(next guardy.PipelineHandler) guardy.PipelineHandler {
    return func(ctx context.Context, input guardy.Input) (guardy.Report, error) {
        start := time.Now()

        report, err := next(ctx, input)

        duration := time.Since(start)
        // Логируем только если пайплайн заблокировал или запросил ретрай
        if report.FinalAction != guardy.Pass {
            log.Printf("Security Intervention: Action=%s, Reason=%s, Time=%v",
                report.FinalAction, report.Reason, duration)
        }

        return report, err
    }
}
7. Критерии приемки (DoD)
[ ] Определены типы PipelineHandler и PipelineMiddleware.

[ ] Добавлена опция WithPipelineMiddleware.

[ ] Логика метода Run инкапсулирована в хендлер и успешно оборачивается при сборке NewPipeline.

[ ] Порядок выполнения мидлваров: первый добавленный оборачивает все остальные (выполняется первым на входе и последним на выходе).

[ ] Тесты: В pipeline_test.go добавлен тест, проверяющий:

Что мидлвар вызывается и имеет доступ к Input до выполнения проверок.

Что мидлвар получает итоговый Report после выполнения.

Что порядок вызова нескольких мидлваров соблюдается.

[ ] При отсутствии переданных мидлваров (строгая опциональность) цепочка не создается, лишние аллокации не происходят, Run вызывает базовую логику напрямую.

[ ] Обновлен README.md с описанием разницы между Middleware (для узлов/валидаторов) и PipelineMiddleware (для всего процесса).
~~~~~~
