---
id: 0018
title: "Согласовать решения и композицию валидаторов"
status: done
priority: high
created: 2026-10-04
---

## Зачем

Чтобы последовательность проверок не потеряла отказ или причину остановки.

## Что сделать

Согласовать решения и композицию валидаторов. Полное задание приведено ниже в редакции того периода.

## Критерии готовности

См. требования и сценарии в исходном задании. Связанная ревизия [dce6260](https://github.com/skosovsky/guardy/commit/dce6260a7d1acab84fc4bc5b1c97de23fe48cc99).

## Заметки

Архив. Источник — `.cursor/task/task18.md`. Это исторический текст, команды и ссылки относятся к прежней рабочей копии.

~~~~~~text
# Task 18: единая семантика решений и безопасная композиция валидаторов

Статус: DONE — обе независимые приёмки завершены 2026-10-04. Приоритет: P1. Общие соглашения: [README](README.md).

## Цель

Устранить ослабление enforcement при нормализации, shadow и оборачивании валидаторов.
Один результат проверки должен сохранять смысл на всех границах независимо от того,
каким конструктором или adapter он получен. Clear break разрешён и предпочтителен,
если текущие дублирующие control fields делают контракт неоднозначным.

## Основания в коде

- `llm_judge.go`, `LLMJudge.Validate`: `FinishReport(&out, ControlSpec{Action: out.Action})`
  повторно применяет defaults к уже полученному решению. `report_control.go` обнуляет
  `Fatal` и заменяет `Retryable`; `report_helpers.go` сохраняет заранее заданный Disposition.
- Воспроизведено: Judge `ActionPass, Fatal:true` → итоговый pass; `ActionRetry,
  Retryable:false` → retryable correction. Результат зависит от наличия готового Disposition.
- `llm_judge.go`, `pipeline.go:shouldShortCircuitValidator`, `guardy.go:Decision`:
  shadow Block исключается до проверки системной ошибки. Воспроизведено:
  `ActionBlock, DispositionSystemFault` + shadow → pass с `err == nil`.
- `ext/map_slice.go` и `mapper.go` ветвятся по Action; `ext/jsonredact/jsonredact.go`
  использует последний leaf report. Требуется проверить композицию не только Block,
  но и fatal pass/redact, report-only fault, shadow и PayloadKind. Для этих дополнительных
  комбинаций сначала написать contract tests, не объявлять все их поведение доказанным багом.

## Контракт и реализация

1. Зафиксировать единственный источник истины для enforcement и правила построения
   Report/Decision. Defaults допустимы при создании решения, но не могут повторно
   ослаблять готовый результат подключённого validator/Judge. Противоречивые состояния
   должны иметь документированный безопасный исход или отклоняться; unknown enum не pass.
2. Сохранить канонические `Decision`/`PolicyFailure` либо заменить их одним согласованным
   контрактом без параллельной модели. Удалить лишние flags/helpers, если выбран clear break;
   не добавлять очередной слой исправления противоречий только в LLMJudge.
3. Shadow отключает enforcement наблюдаемого policy violation, но не превращает error,
   invalid detector result или explicit system fault в allow. Определить отдельно, какие
   корректирующие и блокирующие исходы разрешено наблюдать в shadow.
4. Общая семантика композиции: проверенные deny/fault не теряются при последующих pass
   или mutations; redaction не стирает более строгий PayloadKind. Short-circuit может
   не вызывать оставшиеся проверки — контракт не обещает обнаружение невыполненных faults.
5. Проверить `Map`, `MapJSONRawMessage`, `MapSlice`, middleware и recursive JSON adapter.
   Использовать общий механизм смысловой композиции вместо новых локальных switch по Action.
   JSON-specific traversal/числа/schema реализуются в task19, семантика исходов принадлежит этой задаче.
6. Сохранить разделение safe public text и внутренних evidence/feedback. Хост выбирает
   retry budget и исполняет route; библиотека не запускает workflow и не выдаёт approval.

## Приёмка

- Матрица raw report / helper-built report / Judge / mapped validator даёт одинаковые
  canonical decisions для эквивалентного смысла; три воспроизведения выше больше не дают allow/ослабление.
- Fault с shadow останавливает mandatory boundary и не вызывает handler/consumer.
- AAA-тесты покрывают fast, policy, slow phases, mapped struct/slice, args, delivery и
  whole-response release. Проверять реальный счётчик handler calls и delivered bytes.
- Перестановка pass/redact вокруг уже обнаруженного запрета не превращает исход в allow;
  одинаковый enforcement не требует одинакового порядка диагностических reports.
- Сохраняются `errors.As`/`errors.Is`, правила fallback и нулевого retry budget.
- Тесты на unknown/conflicting state и cancellation проверяют безопасный исход.
- Обновлены `CONTRACTS.md`, core/ext builders, `guardytest`, examples и все nested modules.
  Старые сигнатуры и прежние противоречивые control paths удалены, а не deprecated.

## Вне задачи

Качество модели-судьи, промпт judge, авторизация инструментов, обработка истории агента,
хранилище фактов и policy DSL. Guardy нормализует результат caller-supplied проверки,
но не доказывает истинность её содержательного вывода.

## Результат приёмки

Полнота 100% (13/13), корректность принята без подтверждённых незакрытых дефектов.
Отчёты: [полнота](reports/task18-completeness.md), [корректность](reports/task18-correctness.md).
Targeted tests, make test (race, все 18 модулей), make lint (все 18 модулей, 0 issues),
git diff --check прошли. Локальный linter 2.14.0 из ранее проверенного архива;
системный 2.12.2 несовместим с Go 1.27.1. История промежуточной приёмки сохранена.
Локальный коммит: `dce6260` — `fix: decisions`.
~~~~~~
